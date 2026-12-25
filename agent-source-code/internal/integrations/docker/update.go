package docker

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"patchmon-agent/internal/integrations/docker/registry"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/distribution/reference"
	"github.com/moby/moby/api/pkg/authconfig"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	registrytypes "github.com/moby/moby/api/types/registry"
	"github.com/moby/moby/client"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
)

const (
	// updateSettleTime is how long a container without a health check has to keep running.
	updateSettleTime   = 10 * time.Second
	updatePollInterval = time.Second
	maxHealthWait      = 15 * time.Minute
	containerOpTimeout = 10 * time.Minute
	failedLogLines     = "30"
	maxFailedLogBytes  = 16 << 10
	maxParallelPulls   = 3
)

// updateAPI is the part of the Docker client that a container update needs.
type updateAPI interface {
	ContainerInspect(ctx context.Context, id string, o client.ContainerInspectOptions) (client.ContainerInspectResult, error)
	ContainerList(ctx context.Context, o client.ContainerListOptions) (client.ContainerListResult, error)
	ContainerStop(ctx context.Context, id string, o client.ContainerStopOptions) (client.ContainerStopResult, error)
	ContainerStart(ctx context.Context, id string, o client.ContainerStartOptions) (client.ContainerStartResult, error)
	ContainerRename(ctx context.Context, id string, o client.ContainerRenameOptions) (client.ContainerRenameResult, error)
	ContainerCreate(ctx context.Context, o client.ContainerCreateOptions) (client.ContainerCreateResult, error)
	ContainerRemove(ctx context.Context, id string, o client.ContainerRemoveOptions) (client.ContainerRemoveResult, error)
	ContainerLogs(ctx context.Context, id string, o client.ContainerLogsOptions) (client.ContainerLogsResult, error)
	NetworkConnect(ctx context.Context, id string, o client.NetworkConnectOptions) (client.NetworkConnectResult, error)
	ImageInspect(ctx context.Context, id string, o ...client.ImageInspectOption) (client.ImageInspectResult, error)
	ImagePull(ctx context.Context, ref string, o client.ImagePullOptions) (client.ImagePullResponse, error)
	ImageRemove(ctx context.Context, id string, o client.ImageRemoveOptions) (client.ImageRemoveResult, error)
}

var (
	// replacing lets one update at a time replace containers. A few pulls may overlap.
	replacing = make(chan struct{}, 1)
	pulling   = make(chan struct{}, maxParallelPulls)

	// replacedIDs maps containers that an update replaced to their new IDs. Updating several
	// containers at once can recreate one of them as a dependent before its own turn comes.
	replacedIDs sync.Map
)

func (u *containerUpdater) currentID(id string) string {
	for {
		next, ok := u.replaced.Load(id)
		if !ok {
			return id
		}
		id = next.(string)
	}
}

func acquire(ctx context.Context, slots chan struct{}) error {
	select {
	case slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// UpdateOptions are the choices for one container update.
type UpdateOptions struct {
	// RemoveOldImage deletes the replaced image when nothing uses it any more.
	RemoveOldImage bool
	// SkipImageID is an image that already failed. The container is left alone while its tag
	// still points at that image.
	SkipImageID string
}

type containerUpdater struct {
	api      updateAPI
	log      func(string)
	auth     func(ctx context.Context, repository, tag string) string
	hostname string
	settle   time.Duration
	poll     time.Duration
	opts     UpdateOptions
	replaced *sync.Map
}

// UpdateContainer pulls the image behind the container's tag and replaces the container, and
// those that share its namespaces or volumes, with new ones that keep all settings. When a
// new container does not come up, the previous ones are put back, and the ID of the image that
// failed is returned with the error. It is also returned when that image was skipped.
func (d *Integration) UpdateContainer(ctx context.Context, containerID string, opts UpdateOptions, log func(string)) (string, error) {
	if d.client == nil && !d.IsAvailable() {
		return "", ErrDockerUnavailable
	}
	hostname, _ := os.Hostname()
	u := &containerUpdater{
		api:      d.client,
		log:      func(s string) { log(s + "\n") },
		auth:     registryAuth,
		hostname: hostname,
		settle:   updateSettleTime,
		poll:     updatePollInterval,
		opts:     opts,
		replaced: &replacedIDs,
	}
	return u.update(ctx, containerID)
}

func registryAuth(ctx context.Context, repository, tag string) string {
	creds, err := registry.LoadDockerConfig(registry.DefaultDockerConfigPath())
	if err != nil {
		return ""
	}
	host := registry.ParseRef(repository, tag).Host
	cred, ok := creds.Lookup(ctx, host)
	if !ok {
		return ""
	}
	if host == registry.DockerHubHost {
		host = "https://index.docker.io/v1/"
	}
	auth, err := authconfig.Encode(registrytypes.AuthConfig{
		Username: cred.Username, Password: cred.Password, IdentityToken: cred.IdentityToken, ServerAddress: host,
	})
	if err != nil {
		return ""
	}
	return auth
}

func (u *containerUpdater) update(ctx context.Context, id string) (failedImageID string, err error) {
	in, err := u.inspect(ctx, u.currentID(id))
	if err != nil {
		return "", err
	}
	if err := u.checkReplaceable(in); err != nil {
		return "", err
	}
	newImage, err := u.fetchImage(ctx, in)
	if err != nil {
		return "", err
	}

	if err := acquire(ctx, replacing); err != nil {
		return "", err
	}
	defer func() { <-replacing }()
	// The container may have changed during the pull or while waiting for another update.
	if in, err = u.inspect(ctx, u.currentID(id)); err != nil {
		return "", err
	}
	if err := u.checkReplaceable(in); err != nil {
		return "", err
	}
	if in.Image == newImage {
		u.log("The container already runs the newest image for its tag. Nothing was changed.")
		return "", nil
	}
	if newImage == u.opts.SkipImageID {
		u.log("Skipped: the last update to this image failed. The container is updated automatically again once there is a newer image. To retry this one, update the container by hand.")
		return newImage, nil
	}
	steps, err := u.plan(ctx, in)
	if err != nil {
		return "", err
	}
	// From here on a time limit must not leave the host with half of the containers.
	if err := u.replace(context.WithoutCancel(ctx), steps); err != nil {
		return newImage, err
	}
	return "", nil
}

func (u *containerUpdater) inspect(ctx context.Context, id string) (*container.InspectResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, containerInspectTimeout)
	defer cancel()
	res, err := u.api.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if cerrdefs.IsNotFound(err) {
		return nil, errors.New("the container no longer exists, it may have been recreated in the meantime")
	}
	if err != nil {
		return nil, fmt.Errorf("read the container: %w", err)
	}
	in := &res.Container
	if in.Config == nil || in.HostConfig == nil || in.State == nil {
		return nil, errors.New("docker returned an incomplete description of the container")
	}
	return in, nil
}

func containerName(in *container.InspectResponse) string { return strings.TrimPrefix(in.Name, "/") }

// checkReplaceable refuses containers that cannot be recreated or that something else manages.
func (u *containerUpdater) checkReplaceable(in *container.InspectResponse) error {
	name := containerName(in)
	for label, manager := range map[string]string{
		"com.docker.swarm.service.id": "Docker Swarm",
		"io.kubernetes.pod.name":      "Kubernetes",
	} {
		if in.Config.Labels[label] != "" {
			return fmt.Errorf("%s is managed by %s, update it there", name, manager)
		}
	}
	switch {
	case in.HostConfig.AutoRemove:
		return fmt.Errorf("%s was started with --rm, so Docker deletes it when it stops and it could not be restored", name)
	case in.State.Paused:
		return fmt.Errorf("%s is paused, unpause it first", name)
	case u.hostname != "" && u.hostname == shortID(in.ID):
		return errors.New("the Patchhaven agent runs in this container and cannot replace itself")
	}
	return nil
}

// fetchImage pulls the container's tag and returns the ID of the image it now points at.
func (u *containerUpdater) fetchImage(ctx context.Context, in *container.InspectResponse) (string, error) {
	raw := in.Config.Image
	ref := parseImageRef(raw)
	switch {
	case ref.Digest != "":
		return "", fmt.Errorf("the container is pinned to the digest of %s, so there is no newer image for it", ref.Repository)
	case !ref.isNamed():
		return "", errors.New("the container was created from an image ID instead of a tag, so there is no tag to update from")
	}
	named, err := reference.ParseNormalizedNamed(raw)
	if err != nil {
		return "", fmt.Errorf("read the image name: %w", err)
	}

	local, localErr := u.api.ImageInspect(ctx, raw)
	if localErr != nil && !cerrdefs.IsNotFound(localErr) {
		return "", fmt.Errorf("read image %s: %w", raw, localErr)
	}
	newerLocal := localErr == nil && local.ID != in.Image
	if localErr == nil && len(local.RepoDigests) == 0 {
		if !newerLocal {
			return "", fmt.Errorf("%s was built on this host and has no registry to update from", raw)
		}
		u.log("Using the newer image " + raw + " that was built on this host.")
		return local.ID, nil
	}

	pullErr := u.pull(ctx, reference.TagNameOnly(named).String(), u.auth(ctx, ref.Repository, ref.Tag), u.foreignPlatform(ctx, in))
	if pullErr != nil {
		if !newerLocal || ctx.Err() != nil {
			return "", fmt.Errorf("pull %s: %w", raw, pullErr)
		}
		u.log(fmt.Sprintf("Could not pull %s (%v). Using the newer image that is already on this host.", raw, pullErr))
		return local.ID, nil
	}
	img, err := u.api.ImageInspect(ctx, raw)
	if err != nil {
		return "", fmt.Errorf("read image %s: %w", raw, err)
	}
	return img.ID, nil
}

func (u *containerUpdater) pull(ctx context.Context, ref, auth string, platform *ocispec.Platform) error {
	if err := acquire(ctx, pulling); err != nil {
		return err
	}
	defer func() { <-pulling }()
	u.log("Pulling " + ref)
	opts := client.ImagePullOptions{RegistryAuth: auth}
	if platform != nil {
		opts.Platforms = []ocispec.Platform{*platform}
	}
	resp, err := u.api.ImagePull(ctx, ref, opts)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Close() }()
	for msg, err := range resp.JSONMessages(ctx) {
		switch {
		case err != nil:
			return err
		case msg.Error != nil:
			return msg.Error
		case msg.ID == "" && msg.Status != "":
			u.log(msg.Status)
		}
	}
	return ctx.Err()
}

// foreignPlatform returns the container's platform when it is not the host's own.
func (u *containerUpdater) foreignPlatform(ctx context.Context, in *container.InspectResponse) *ocispec.Platform {
	var p *ocispec.Platform
	if in.ImageManifestDescriptor != nil {
		p = in.ImageManifestDescriptor.Platform
	}
	if p == nil {
		img, err := u.api.ImageInspect(ctx, in.Image)
		if err != nil {
			return nil
		}
		p = &ocispec.Platform{OS: img.Os, Architecture: img.Architecture, Variant: img.Variant}
	}
	if p.OS == "" || p.Architecture == "" || p.Architecture == runtime.GOARCH {
		return nil
	}
	return &ocispec.Platform{OS: p.OS, Architecture: p.Architecture, Variant: p.Variant}
}

// updateStep is one container to replace, and how far that got.
type updateStep struct {
	old      *container.InspectResponse
	name     string
	backup   string
	recreate recreateSpec
	running  bool

	stopped bool
	renamed bool
	newID   string
}

// plan lists the container and everything that has to be recreated with it, in start order.
func (u *containerUpdater) plan(ctx context.Context, target *container.InspectResponse) ([]*updateStep, error) {
	list, err := u.api.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}
	var others []*container.InspectResponse
	for _, c := range list.Items {
		if c.ID == target.ID {
			continue
		}
		in, err := u.inspect(ctx, c.ID)
		if err != nil {
			return nil, fmt.Errorf("check which containers depend on this one: %w", err)
		}
		others = append(others, in)
	}

	affected := []*container.InspectResponse{target}
	for i := 0; i < len(affected); i++ {
		others = slices.DeleteFunc(others, func(c *container.InspectResponse) bool {
			if !dependsOn(c, affected[i]) {
				return false
			}
			affected = append(affected, c)
			return true
		})
	}

	steps := make([]*updateStep, 0, len(affected))
	for i, in := range affected {
		if i > 0 {
			if err := u.checkReplaceable(in); err != nil {
				return nil, fmt.Errorf("a container that depends on this one cannot be recreated: %w", err)
			}
		}
		oldImage, err := u.api.ImageInspect(ctx, in.Image)
		if cerrdefs.IsNotFound(err) {
			return nil, fmt.Errorf("the image that %s was created from is no longer on this host, so its own settings cannot be told apart from the image's defaults. Recreate it by hand, for example with docker compose up -d", containerName(in))
		}
		if err != nil {
			return nil, fmt.Errorf("read the current image of %s: %w", containerName(in), err)
		}
		imageRef, imageID := in.Config.Image, in.Image
		if img, err := u.api.ImageInspect(ctx, imageRef); err == nil {
			imageID = u.composeImageID(ctx, in, img.ID)
		} else {
			imageRef = in.Image
		}
		name := containerName(in)
		steps = append(steps, &updateStep{
			old:     in,
			name:    name,
			backup:  name + "-patchmon-old-" + shortID(in.ID),
			running: in.State.Running,
			recreate: recreateSpec{
				in: in, oldImage: oldImage.Config, imageRef: imageRef, imageID: imageID,
				hostname: u.hostname, platform: u.foreignPlatform(ctx, in),
			},
		})
	}
	return steps, nil
}

// composeImageID returns the ID that Compose records for the container's image: with the
// containerd image store that is the one of the container's platform, not of the whole index.
func (u *containerUpdater) composeImageID(ctx context.Context, in *container.InspectResponse, id string) string {
	if in.ImageManifestDescriptor == nil || in.ImageManifestDescriptor.Platform == nil {
		return id
	}
	img, err := u.api.ImageInspect(ctx, in.Config.Image, client.ImageInspectWithPlatform(in.ImageManifestDescriptor.Platform))
	if err != nil {
		return id
	}
	return img.ID
}

func (u *containerUpdater) replace(ctx context.Context, steps []*updateStep) error {
	if len(steps) > 1 {
		names := make([]string, 0, len(steps)-1)
		for _, s := range steps[1:] {
			names = append(names, s.name)
		}
		u.log("Also recreating what depends on this container: " + strings.Join(names, ", "))
	}
	if err := u.swap(ctx, steps); err != nil {
		u.log("Failed: " + err.Error())
		if rbErr := u.rollback(ctx, steps); rbErr != nil {
			return fmt.Errorf("%w. The previous version could not be fully restored: %w", err, rbErr)
		}
		return fmt.Errorf("%w. The previous version was restored", err)
	}
	for _, s := range steps {
		u.replaced.Store(s.old.ID, s.newID)
	}
	for _, s := range slices.Backward(steps) {
		// Volumes stay: the new container uses them.
		if err := u.remove(ctx, s.old.ID); err != nil {
			u.log(fmt.Sprintf("Could not remove the previous container, delete %s by hand: %v", s.backup, err))
		}
	}
	if u.opts.RemoveOldImage {
		u.removeOldImages(ctx, steps)
	}
	u.log("Update finished.")
	return nil
}

// removeOldImages deletes the images that this update replaced. An image stays when a
// container uses it or when it is known by a name other than the updated tag. Failing to
// delete one does not fail the update.
func (u *containerUpdater) removeOldImages(ctx context.Context, steps []*updateStep) {
	list, err := u.api.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		u.log(fmt.Sprintf("Kept the previous images: %v", err))
		return
	}
	usedBy := map[string][]string{}
	for _, c := range list.Items {
		usedBy[c.ImageID] = append(usedBy[c.ImageID], c.ID)
	}
	done := map[string]bool{}
	for _, s := range steps {
		id := s.old.Image
		if done[id] || slices.Contains(usedBy[id], s.newID) {
			continue // Dependents are often recreated from the image they had.
		}
		done[id] = true
		err := errors.New("a container still uses it")
		if len(usedBy[id]) == 0 {
			err = u.removeOldImage(ctx, id, parseImageRef(s.old.Config.Image).Repository)
		}
		if err != nil {
			u.log(fmt.Sprintf("Kept the previous image %s of %s: %v", shortID(id), s.name, err))
		}
	}
}

func (u *containerUpdater) removeOldImage(ctx context.Context, id, repository string) error {
	ctx, cancel := context.WithTimeout(ctx, containerOpTimeout)
	defer cancel()
	img, err := u.api.ImageInspect(ctx, id)
	if cerrdefs.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(img.RepoTags) > 0 {
		return fmt.Errorf("it is still tagged as %s", strings.Join(img.RepoTags, ", "))
	}
	for _, d := range img.RepoDigests {
		if parseImageRef(d).Repository != repository {
			return fmt.Errorf("it is also known as %s", d)
		}
	}
	// Without force, Docker itself refuses when a container or another image needs it.
	if _, err := u.api.ImageRemove(ctx, id, client.ImageRemoveOptions{}); err != nil && !cerrdefs.IsNotFound(err) {
		return err
	}
	u.log("Removed the previous image " + shortID(id))
	return nil
}

func (u *containerUpdater) swap(ctx context.Context, steps []*updateStep) error {
	for _, s := range slices.Backward(steps) {
		if !s.running {
			continue
		}
		u.log("Stopping " + s.name)
		s.stopped = true
		if err := u.stop(ctx, s.old.ID); err != nil {
			return fmt.Errorf("stop %s: %w", s.name, err)
		}
	}
	replaced := make(map[string]string, len(steps))
	for _, s := range steps {
		if err := u.create(ctx, s, replaced); err != nil {
			return err
		}
		replaced[s.old.ID] = s.newID
		if !s.running {
			u.log(s.name + " was not running, so the new container is not started.")
			continue
		}
		u.log("Starting " + s.name)
		err := u.start(ctx, s.newID)
		if err == nil {
			// A container that was unhealthy before may stay so without failing the update.
			h := s.old.State.Health
			err = u.waitReady(ctx, s.newID, h == nil || h.Status != container.Unhealthy)
		}
		if err != nil {
			u.logTail(ctx, s)
			return fmt.Errorf("the new container %s did not come up: %w", s.name, err)
		}
	}
	return nil
}

func (u *containerUpdater) create(ctx context.Context, s *updateStep, replaced map[string]string) error {
	ctx, cancel := context.WithTimeout(ctx, containerOpTimeout)
	defer cancel()
	if _, err := u.api.ContainerRename(ctx, s.old.ID, client.ContainerRenameOptions{NewName: s.backup}); err != nil {
		return fmt.Errorf("rename %s: %w", s.name, err)
	}
	s.renamed = true
	opts, networks := s.recreate.build(replaced)
	opts.Name = s.name
	u.log("Creating " + s.name + " from " + s.recreate.imageRef)
	res, err := u.api.ContainerCreate(ctx, opts)
	if err != nil {
		return fmt.Errorf("create the new container %s: %w", s.name, err)
	}
	s.newID = res.ID
	for _, w := range res.Warnings {
		u.log("Docker warning: " + w)
	}
	for _, n := range networks {
		if _, err := u.api.NetworkConnect(ctx, n.name, client.NetworkConnectOptions{Container: res.ID, EndpointConfig: n.endpoint}); err != nil {
			return fmt.Errorf("connect %s to network %s: %w", s.name, n.name, err)
		}
	}
	return nil
}

// rollback removes what swap created and brings the previous containers back.
func (u *containerUpdater) rollback(ctx context.Context, steps []*updateStep) error {
	u.log("Restoring the previous version")
	var errs []error
	for _, s := range slices.Backward(steps) {
		if s.newID != "" {
			if err := u.remove(ctx, s.newID); err != nil {
				errs = append(errs, fmt.Errorf("remove the new %s: %w", s.name, err))
			}
		}
		if s.renamed {
			if _, err := u.api.ContainerRename(ctx, s.old.ID, client.ContainerRenameOptions{NewName: s.name}); err != nil {
				errs = append(errs, fmt.Errorf("rename %s back to %s: %w", s.backup, s.name, err))
			}
		}
	}
	for _, s := range steps {
		if !s.stopped {
			continue
		}
		if err := u.start(ctx, s.old.ID); err != nil {
			errs = append(errs, fmt.Errorf("start the previous %s: %w", s.name, err))
		}
	}
	return errors.Join(errs...)
}

func (u *containerUpdater) stop(ctx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(ctx, containerOpTimeout)
	defer cancel()
	_, err := u.api.ContainerStop(ctx, id, client.ContainerStopOptions{})
	return err
}

func (u *containerUpdater) start(ctx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(ctx, containerOpTimeout)
	defer cancel()
	_, err := u.api.ContainerStart(ctx, id, client.ContainerStartOptions{})
	return err
}

func (u *containerUpdater) remove(ctx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(ctx, containerOpTimeout)
	defer cancel()
	_, err := u.api.ContainerRemove(ctx, id, client.ContainerRemoveOptions{Force: true})
	return err
}

// waitReady waits until a started container is healthy, or keeps running when it has no
// health check.
func (u *containerUpdater) waitReady(ctx context.Context, id string, needHealthy bool) error {
	started := time.Now()
	announced := false
	for {
		in, err := u.inspect(ctx, id)
		if err != nil {
			return err
		}
		st := in.State
		if st.Restarting || in.RestartCount > 0 || !st.Running {
			return fmt.Errorf("it stopped with exit code %d", st.ExitCode)
		}
		waited := time.Since(started)
		status := container.NoHealthcheck
		if st.Health != nil {
			status = st.Health.Status
		}
		switch status {
		case container.Healthy:
			return nil
		case container.Starting:
			if limit := healthLimit(in.Config.Healthcheck); waited > limit {
				return fmt.Errorf("its health check did not pass within %s", limit)
			}
			if !announced {
				announced = true
				u.log("Waiting for the health check")
			}
		case container.Unhealthy:
			if needHealthy {
				return errors.New("its health check failed")
			}
			if waited >= u.settle {
				return nil
			}
		default:
			if waited >= u.settle {
				return nil
			}
		}
		select {
		case <-time.After(u.poll):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// healthLimit is when Docker must have decided about a health check, with some slack.
func healthLimit(hc *container.HealthConfig) time.Duration {
	interval, timeout, retries, startPeriod := 30*time.Second, 30*time.Second, 3, time.Duration(0)
	if hc != nil {
		if hc.Interval > 0 {
			interval = hc.Interval
		}
		if hc.Timeout > 0 {
			timeout = hc.Timeout
		}
		if hc.Retries > 0 {
			retries = min(hc.Retries, 1000)
		}
		startPeriod = hc.StartPeriod
	}
	startPeriod = min(startPeriod, maxHealthWait)
	perTry := min(interval, maxHealthWait) + min(timeout, maxHealthWait)
	return min(startPeriod+perTry*time.Duration(retries+1)+30*time.Second, maxHealthWait)
}

// logTail shows why a container failed, since the rollback deletes it.
func (u *containerUpdater) logTail(ctx context.Context, s *updateStep) {
	ctx, cancel := context.WithTimeout(ctx, containerInspectTimeout)
	defer cancel()
	res, err := u.api.ContainerLogs(ctx, s.newID, client.ContainerLogsOptions{ShowStdout: true, ShowStderr: true, Tail: failedLogLines})
	if err != nil {
		return
	}
	defer func() { _ = res.Close() }()
	var buf bytes.Buffer
	if s.old.Config.Tty {
		_, _ = buf.ReadFrom(res)
	} else {
		_, _ = stdcopy.StdCopy(&buf, &buf, res)
	}
	out := buf.Bytes()
	if len(out) > maxFailedLogBytes {
		out = out[len(out)-maxFailedLogBytes:]
	}
	if text := strings.TrimSpace(strings.ToValidUTF8(string(out), "")); text != "" {
		u.log("Last log lines of the new " + s.name + ":\n" + text)
	}
}
