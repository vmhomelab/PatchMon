package docker

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	v1 "github.com/moby/docker-image-spec/specs-go/v1"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	oldImageID = "sha256:old"
	newImageID = "sha256:new"
	testDigest = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
)

// fakeDocker holds containers by ID. Methods it does not override panic.
type fakeDocker struct {
	updateAPI
	containers map[string]*container.InspectResponse
	images     map[string]image.InspectResponse
	pullErr    error
	failNew    string // name of a container whose replacement exits at once
	created    []client.ContainerCreateOptions
	removed    []string // images
	opts       UpdateOptions
	replaced   sync.Map
	failedID   string // image the last update reported as failed
}

func (f *fakeDocker) get(id string) (*container.InspectResponse, error) {
	if c := f.containers[id]; c != nil {
		return c, nil
	}
	return nil, cerrdefs.ErrNotFound
}

func (f *fakeDocker) byName(name string) *container.InspectResponse {
	for _, c := range f.containers {
		if c.Name == "/"+name {
			return c
		}
	}
	return nil
}

func (f *fakeDocker) ContainerInspect(_ context.Context, id string, _ client.ContainerInspectOptions) (client.ContainerInspectResult, error) {
	c, err := f.get(id)
	if err != nil {
		return client.ContainerInspectResult{}, err
	}
	cp, st := *c, *c.State
	cp.State = &st
	return client.ContainerInspectResult{Container: cp}, nil
}

func (f *fakeDocker) ContainerList(context.Context, client.ContainerListOptions) (client.ContainerListResult, error) {
	var out client.ContainerListResult
	for id, c := range f.containers {
		out.Items = append(out.Items, container.Summary{ID: id, ImageID: c.Image})
	}
	return out, nil
}

func (f *fakeDocker) ContainerStop(_ context.Context, id string, _ client.ContainerStopOptions) (client.ContainerStopResult, error) {
	c, err := f.get(id)
	if err == nil {
		c.State.Running = false
	}
	return client.ContainerStopResult{}, err
}

func (f *fakeDocker) ContainerStart(_ context.Context, id string, _ client.ContainerStartOptions) (client.ContainerStartResult, error) {
	c, err := f.get(id)
	if err == nil {
		c.State.Running = !strings.HasPrefix(id, "new-") || f.failNew != containerName(c)
	}
	return client.ContainerStartResult{}, err
}

func (f *fakeDocker) ContainerRename(_ context.Context, id string, o client.ContainerRenameOptions) (client.ContainerRenameResult, error) {
	c, err := f.get(id)
	if err == nil && f.byName(o.NewName) != nil {
		err = errors.New("name in use")
	}
	if err == nil {
		c.Name = "/" + o.NewName
	}
	return client.ContainerRenameResult{}, err
}

func (f *fakeDocker) ContainerCreate(_ context.Context, o client.ContainerCreateOptions) (client.ContainerCreateResult, error) {
	if f.byName(o.Name) != nil {
		return client.ContainerCreateResult{}, errors.New("name in use")
	}
	f.created = append(f.created, o)
	id := "new-" + o.Name
	f.containers[id] = &container.InspectResponse{
		ID: id, Name: "/" + o.Name, Image: f.images[o.Config.Image].ID, State: &container.State{ExitCode: 7}, Config: o.Config, HostConfig: o.HostConfig,
	}
	return client.ContainerCreateResult{ID: id}, nil
}

func (f *fakeDocker) ContainerRemove(_ context.Context, id string, o client.ContainerRemoveOptions) (client.ContainerRemoveResult, error) {
	if o.RemoveVolumes {
		return client.ContainerRemoveResult{}, errors.New("volumes must be kept")
	}
	_, err := f.get(id)
	delete(f.containers, id)
	return client.ContainerRemoveResult{}, err
}

func (f *fakeDocker) ContainerLogs(context.Context, string, client.ContainerLogsOptions) (client.ContainerLogsResult, error) {
	return nil, errors.New("no logs")
}

func (f *fakeDocker) ImageInspect(_ context.Context, id string, _ ...client.ImageInspectOption) (client.ImageInspectResult, error) {
	img, ok := f.images[id]
	if !ok {
		return client.ImageInspectResult{}, cerrdefs.ErrNotFound
	}
	return client.ImageInspectResult{InspectResponse: img}, nil
}

func (f *fakeDocker) ImagePull(context.Context, string, client.ImagePullOptions) (client.ImagePullResponse, error) {
	return nil, f.pullErr
}

func (f *fakeDocker) ImageRemove(_ context.Context, id string, o client.ImageRemoveOptions) (client.ImageRemoveResult, error) {
	if o.Force {
		return client.ImageRemoveResult{}, errors.New("images must not be removed by force")
	}
	f.removed = append(f.removed, id)
	return client.ImageRemoveResult{}, nil
}

func fakeContainer(id, name, img string, running bool) *container.InspectResponse {
	return &container.InspectResponse{
		ID: id, Name: "/" + name, Image: oldImageID,
		State:      &container.State{Running: running},
		Config:     &container.Config{Image: img},
		HostConfig: &container.HostConfig{},
	}
}

// newFakeDocker has "web", with a newer image already on the host, and "side" in its
// network namespace. The registry is unreachable, which must not matter then.
func newFakeDocker() *fakeDocker {
	side := fakeContainer("side1", "side", "busybox", true)
	side.HostConfig.NetworkMode = "container:web1"
	return &fakeDocker{
		containers: map[string]*container.InspectResponse{
			"web1": fakeContainer("web1", "web", "app:latest", true), "side1": side,
			"other1": fakeContainer("other1", "other", "busybox", true),
		},
		images: map[string]image.InspectResponse{
			"app:latest": {ID: newImageID, RepoDigests: []string{"app@sha256:1"}},
			"busybox":    {ID: oldImageID},
			oldImageID:   {ID: oldImageID, Config: &v1.DockerOCIImageConfig{}},
		},
		pullErr: errors.New("registry unreachable"),
	}
}

func (f *fakeDocker) setOld(img image.InspectResponse) {
	img.ID, img.Config = oldImageID, &v1.DockerOCIImageConfig{}
	f.images[oldImageID] = img
}

func runUpdate(f *fakeDocker, id string) (string, error) {
	var log strings.Builder
	u := &containerUpdater{
		api: f, log: func(s string) { log.WriteString(s + "\n") }, hostname: "agenthost",
		auth: func(context.Context, string, string) string { return "" }, settle: time.Millisecond, poll: time.Millisecond,
		opts: f.opts, replaced: &f.replaced,
	}
	var err error
	f.failedID, err = u.update(context.Background(), id)
	return log.String(), err
}

func TestUpdateReplacesContainerAndDependents(t *testing.T) {
	f := newFakeDocker()
	log, err := runUpdate(f, "web1")
	require.NoError(t, err, log)
	require.Len(t, f.containers, 3)
	assert.Equal(t, newImageID, f.byName("web").Image)
	assert.True(t, f.byName("web").State.Running)
	assert.Equal(t, container.NetworkMode("container:new-web"), f.byName("side").HostConfig.NetworkMode)
	assert.Equal(t, "other1", f.byName("other").ID, "an unrelated container must not be touched")
}

func TestUpdateRestoresEverythingOnFailure(t *testing.T) {
	for _, failing := range []string{"web", "side"} {
		f := newFakeDocker()
		f.failNew = failing
		_, err := runUpdate(f, "web1")
		require.ErrorContains(t, err, "exit code 7")
		require.ErrorContains(t, err, "The previous version was restored")
		assert.Equal(t, newImageID, f.failedID)
		assert.Empty(t, f.removed)
		require.Len(t, f.containers, 3)
		for name, id := range map[string]string{"web": "web1", "side": "side1"} {
			c := f.byName(name)
			require.NotNil(t, c, name)
			assert.Equal(t, id, c.ID)
			assert.True(t, c.State.Running, name)
		}
	}
}

func TestUpdateKeepsStoppedContainerStopped(t *testing.T) {
	f := newFakeDocker()
	delete(f.containers, "side1")
	f.containers["web1"].State.Running = false
	_, err := runUpdate(f, "web1")
	require.NoError(t, err)
	assert.Equal(t, "new-web", f.byName("web").ID)
	assert.False(t, f.byName("web").State.Running)
}

func TestUpdateRemovesOnlyTheReplacedImage(t *testing.T) {
	tests := map[string]struct {
		change  func(*fakeDocker)
		removed bool
		log     string
	}{
		"unused":                 {func(*fakeDocker) {}, true, "Removed the previous image old"},
		"not asked for":          {func(f *fakeDocker) { f.opts.RemoveOldImage = false }, false, ""},
		"used by another":        {func(f *fakeDocker) { f.containers["other1"].Image = oldImageID }, false, "a container still uses it"},
		"used by a stopped one":  {func(f *fakeDocker) { c := f.containers["other1"]; c.Image, c.State.Running = oldImageID, false }, false, "a container still uses it"},
		"tagged":                 {func(f *fakeDocker) { f.setOld(image.InspectResponse{RepoTags: []string{"app:1.0"}}) }, false, "still tagged as app:1.0"},
		"digest of the same tag": {func(f *fakeDocker) { f.setOld(image.InspectResponse{RepoDigests: []string{"app@" + testDigest}}) }, true, "Removed"},
		"digest elsewhere": {func(f *fakeDocker) {
			f.setOld(image.InspectResponse{RepoDigests: []string{"mirror/app@" + testDigest}})
		}, false, "also known as mirror/app"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			f := newFakeDocker()
			delete(f.containers, "side1")
			f.containers["other1"].Image = "sha256:unrelated"
			f.opts.RemoveOldImage = true
			tt.change(f)
			log, err := runUpdate(f, "web1")
			require.NoError(t, err)
			assert.Contains(t, log, tt.log)
			if tt.removed {
				assert.Equal(t, []string{oldImageID}, f.removed)
			} else {
				assert.Empty(t, f.removed)
			}
		})
	}
}

func TestUpdateSkipsAnImageThatFailedBefore(t *testing.T) {
	f := newFakeDocker()
	f.opts.SkipImageID = newImageID
	log, err := runUpdate(f, "web1")
	require.NoError(t, err)
	assert.Contains(t, log, "Skipped")
	assert.Equal(t, newImageID, f.failedID)
	assert.Equal(t, "web1", f.byName("web").ID)
	assert.True(t, f.byName("web").State.Running)

	f.opts.SkipImageID = "sha256:older"
	_, err = runUpdate(f, "web1")
	require.NoError(t, err)
	assert.Empty(t, f.failedID)
	assert.Equal(t, "new-web", f.byName("web").ID)
}

func TestUpdateFollowsContainersReplacedAsDependents(t *testing.T) {
	f := newFakeDocker()
	_, err := runUpdate(f, "web1")
	require.NoError(t, err)
	require.Equal(t, "new-side", f.byName("side").ID)
	_, err = runUpdate(f, "side1")
	require.ErrorContains(t, err, "built on this host", "the old ID must lead to the new container")
}

func TestUpdateLeavesContainerAlone(t *testing.T) {
	tests := map[string]struct {
		change func(*fakeDocker, *container.InspectResponse)
		want   string
	}{
		"pull fails": {func(f *fakeDocker, c *container.InspectResponse) {
			c.Image = newImageID
			f.pullErr = errors.New("manifest unknown")
		}, "manifest unknown"},
		"pinned": {func(_ *fakeDocker, c *container.InspectResponse) {
			c.Config.Image = "app@sha256:" + strings.Repeat("a", 64)
		}, "pinned"},
		"image ID": {func(_ *fakeDocker, c *container.InspectResponse) {
			c.Config.Image = "sha256:" + strings.Repeat("a", 64)
		}, "image ID"},
		"swarm": {func(_ *fakeDocker, c *container.InspectResponse) {
			c.Config.Labels = map[string]string{"com.docker.swarm.service.id": "x"}
		}, "Docker Swarm"},
		"--rm":           {func(_ *fakeDocker, c *container.InspectResponse) { c.HostConfig.AutoRemove = true }, "--rm"},
		"paused":         {func(_ *fakeDocker, c *container.InspectResponse) { c.State.Paused = true }, "paused"},
		"local":          {func(_ *fakeDocker, c *container.InspectResponse) { c.Config.Image = "busybox" }, "built on this host"},
		"dependent":      {func(f *fakeDocker, _ *container.InspectResponse) { f.containers["side1"].HostConfig.AutoRemove = true }, "depends on this one"},
		"old image gone": {func(f *fakeDocker, _ *container.InspectResponse) { delete(f.images, oldImageID) }, "no longer on this host"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			f := newFakeDocker()
			tt.change(f, f.containers["web1"])
			_, err := runUpdate(f, "web1")
			require.ErrorContains(t, err, tt.want)
			assert.Empty(t, f.created)
			assert.Equal(t, "web1", f.byName("web").ID)
			assert.True(t, f.byName("web").State.Running)
		})
	}
	_, err := runUpdate(newFakeDocker(), "gone")
	require.ErrorContains(t, err, "no longer exists")
}

func TestRecreateDropsImageDefaultsAndKeepsUserSettings(t *testing.T) {
	id := strings.Repeat("ab", 32)
	in := fakeContainer(id, "web", "app", true)
	in.Config = &container.Config{
		Image: "app", Hostname: id[:12], User: "app", WorkingDir: "/custom",
		Env:          []string{"PATH=/bin", "VERSION=1", "MINE=yes"},
		Entrypoint:   []string{"/entry"},
		Cmd:          []string{"serve"},
		Labels:       map[string]string{"version": "1", "mine": "x", composeImageLabel: oldImageID},
		ExposedPorts: network.PortSet{network.MustParsePort("80/tcp"): {}, network.MustParsePort("81/tcp"): {}},
		Healthcheck:  &container.HealthConfig{Test: []string{"CMD", "check"}, Interval: 5 * time.Second},
	}
	in.HostConfig = &container.HostConfig{
		NetworkMode:  "front",
		PortBindings: network.PortMap{network.MustParsePort("81/tcp"): {{HostPort: "8081"}}},
		Binds:        []string{"named:/named:ro"},
	}
	in.Mounts = []container.MountPoint{
		{Type: mount.TypeVolume, Name: "named", Destination: "/named"},
		{Type: mount.TypeVolume, Name: "anon", Destination: "/data", RW: true},
	}
	ip := netip.MustParseAddr("172.20.0.5")
	in.NetworkSettings = &container.NetworkSettings{Networks: map[string]*network.EndpointSettings{
		"front": {Aliases: []string{"www", id[:12]}, IPAddress: ip, MacAddress: network.HardwareAddr{0x02, 0x42, 172, 20, 0, 5}, IPAMConfig: &network.EndpointIPAMConfig{IPv4Address: ip}},
		"back":  {MacAddress: network.HardwareAddr{2, 1, 1, 1, 1, 1}},
	}}
	img := &v1.DockerOCIImageConfig{}
	img.ImageConfig = ocispec.ImageConfig{
		User: "app", WorkingDir: "/srv", Env: []string{"PATH=/bin", "VERSION=1"}, Entrypoint: []string{"/entry"}, Cmd: []string{"serve"},
		Labels: map[string]string{"version": "1"}, ExposedPorts: map[string]struct{}{"80/tcp": {}, "81/tcp": {}},
	}
	img.Healthcheck = &container.HealthConfig{Test: []string{"CMD", "check"}, Interval: 30 * time.Second}

	opts, rest := recreateSpec{in: in, oldImage: img, imageRef: "app", imageID: newImageID}.build(nil)
	cfg := opts.Config
	assert.Equal(t, []string{"MINE=yes"}, cfg.Env)
	assert.Equal(t, map[string]string{"mine": "x", composeImageLabel: newImageID}, cfg.Labels)
	assert.Empty(t, cfg.Hostname)
	assert.Empty(t, cfg.User)
	assert.Equal(t, "/custom", cfg.WorkingDir)
	assert.Nil(t, cfg.Entrypoint)
	assert.Nil(t, cfg.Cmd)
	assert.Equal(t, network.PortSet{network.MustParsePort("81/tcp"): {}}, cfg.ExposedPorts)
	assert.Equal(t, &container.HealthConfig{Interval: 5 * time.Second}, cfg.Healthcheck)
	assert.Equal(t, []mount.Mount{{Type: mount.TypeVolume, Source: "anon", Target: "/data"}}, opts.HostConfig.Mounts)
	front := opts.NetworkingConfig.EndpointsConfig["front"]
	require.NotNil(t, front)
	assert.Equal(t, []string{"www"}, front.Aliases)
	assert.Equal(t, ip, front.IPAMConfig.IPv4Address)
	assert.Empty(t, front.MacAddress, "an address Docker derived from the IP must not be pinned")
	require.Len(t, rest, 1)
	assert.Equal(t, "back", rest[0].name)
	assert.NotEmpty(t, rest[0].endpoint.MacAddress)
	assert.True(t, slices.Contains(in.Config.Env, "VERSION=1"), "the inspected container must not be modified")

	// Docker ignores the image's command once an entrypoint is set, so it was chosen by the user.
	in.Config.Entrypoint = []string{"/mine"}
	opts, _ = recreateSpec{in: in, oldImage: img, imageRef: "app"}.build(nil)
	assert.Equal(t, []string{"/mine"}, opts.Config.Entrypoint)
	assert.Equal(t, []string{"serve"}, opts.Config.Cmd)
	in.Config.Entrypoint = nil
	opts, _ = recreateSpec{in: in, oldImage: img, imageRef: "app"}.build(nil)
	assert.Equal(t, []string{""}, opts.Config.Entrypoint)
}
