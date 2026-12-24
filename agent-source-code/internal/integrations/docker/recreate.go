package docker

import (
	"bytes"
	"maps"
	"slices"
	"strings"

	"github.com/moby/docker-image-spec/specs-go/v1"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
)

// composeImageLabel holds the image ID that Compose compares to decide about recreating.
const composeImageLabel = "com.docker.compose.image"

// recreateSpec describes how to create a container again from another image.
type recreateSpec struct {
	in       *container.InspectResponse
	oldImage *v1.DockerOCIImageConfig
	imageRef string
	imageID  string
	hostname string
	platform *ocispec.Platform
}

type networkAttachment struct {
	name     string
	endpoint *network.EndpointSettings
}

// build returns the options for the new container and the networks to connect it to
// afterwards: older Docker versions accept only one network at creation. replaced maps the
// IDs of containers that were already recreated to their new IDs.
func (r recreateSpec) build(replaced map[string]string) (client.ContainerCreateOptions, []networkAttachment) {
	host := r.hostConfig(replaced)
	cfg := r.config()
	opts := client.ContainerCreateOptions{Config: cfg, HostConfig: host, Platform: r.platform}

	mode := host.NetworkMode
	if mode.IsContainer() || mode.IsHost() || mode.IsNone() || r.in.NetworkSettings == nil {
		return opts, nil
	}
	endpoints := r.in.NetworkSettings.Networks
	names := slices.Sorted(maps.Keys(endpoints))
	if len(names) == 0 {
		return opts, nil
	}
	primary := slices.IndexFunc(names, func(n string) bool {
		ep := endpoints[n]
		return n == string(mode) || n == "bridge" && (mode == "" || mode.IsDefault()) || ep != nil && ep.NetworkID != "" && ep.NetworkID == string(mode)
	})
	if primary < 0 {
		// It was disconnected from the network it was created in.
		primary = 0
		host.NetworkMode = container.NetworkMode(names[0])
	}
	opts.NetworkingConfig = &network.NetworkingConfig{EndpointsConfig: map[string]*network.EndpointSettings{
		names[primary]: r.endpoint(endpoints[names[primary]]),
	}}
	var rest []networkAttachment
	for i, n := range names {
		if i != primary {
			rest = append(rest, networkAttachment{name: n, endpoint: r.endpoint(endpoints[n])})
		}
	}
	return opts, rest
}

// config keeps what the user set and drops what came from the old image, so that the new
// image's own defaults apply.
func (r recreateSpec) config() *container.Config {
	cfg := *r.in.Config
	cfg.Image = r.imageRef
	cfg.OnBuild = nil
	cfg.Labels = maps.Clone(cfg.Labels)
	cfg.ExposedPorts = maps.Clone(cfg.ExposedPorts)
	cfg.Volumes = maps.Clone(cfg.Volumes)

	if img := r.oldImage; img != nil {
		cfg.Env = slices.DeleteFunc(slices.Clone(cfg.Env), func(e string) bool { return slices.Contains(img.Env, e) })
		maps.DeleteFunc(cfg.Labels, func(k, v string) bool { old, ok := img.Labels[k]; return ok && old == v })
		maps.DeleteFunc(cfg.Volumes, func(k string, _ struct{}) bool { _, ok := img.Volumes[k]; return ok })
		maps.DeleteFunc(cfg.ExposedPorts, func(p network.Port, _ struct{}) bool {
			_, published := r.in.HostConfig.PortBindings[p]
			_, tcpShort := img.ExposedPorts[strings.TrimSuffix(p.String(), "/tcp")]
			_, ok := img.ExposedPorts[p.String()]
			return (ok || tcpShort) && !published
		})
		dropIfEqual(&cfg.User, img.User)
		dropIfEqual(&cfg.WorkingDir, img.WorkingDir)
		dropIfEqual(&cfg.StopSignal, img.StopSignal)
		if slices.Equal(cfg.Shell, img.Shell) {
			cfg.Shell = nil
		}
		// Docker ignores the image's command once an entrypoint is set, so an equal command
		// is only a default when the entrypoint is one as well.
		switch {
		case slices.Equal(cfg.Entrypoint, img.Entrypoint):
			cfg.Entrypoint = nil
			if slices.Equal(cfg.Cmd, img.Cmd) {
				cfg.Cmd = nil
			}
		case len(cfg.Entrypoint) == 0:
			cfg.Entrypoint = []string{""} // The user cleared the image's entrypoint.
		}
		cfg.Healthcheck = userHealthcheck(cfg.Healthcheck, img.Healthcheck)
	}

	if _, ok := cfg.Labels[composeImageLabel]; ok {
		cfg.Labels[composeImageLabel] = r.imageID
	}
	host := r.in.HostConfig
	switch {
	case host.NetworkMode.IsContainer():
		cfg.Hostname, cfg.Domainname, cfg.ExposedPorts = "", "", nil
	case host.UTSMode.IsHost(), cfg.Hostname == shortID(r.in.ID), host.NetworkMode.IsHost() && cfg.Hostname == r.hostname:
		cfg.Hostname = ""
	}
	return &cfg
}

func dropIfEqual(v *string, imageDefault string) {
	if *v == imageDefault {
		*v = ""
	}
}

// userHealthcheck keeps the fields that differ from the image. Docker fills in the others.
func userHealthcheck(hc, img *container.HealthConfig) *container.HealthConfig {
	if hc == nil || img == nil {
		return hc
	}
	out := *hc
	if slices.Equal(out.Test, img.Test) {
		out.Test = nil
	}
	if out.Interval == img.Interval {
		out.Interval = 0
	}
	if out.Timeout == img.Timeout {
		out.Timeout = 0
	}
	if out.StartPeriod == img.StartPeriod {
		out.StartPeriod = 0
	}
	if out.StartInterval == img.StartInterval {
		out.StartInterval = 0
	}
	if out.Retries == img.Retries {
		out.Retries = 0
	}
	if len(out.Test) == 0 && out.Interval == 0 && out.Timeout == 0 && out.StartPeriod == 0 && out.StartInterval == 0 && out.Retries == 0 {
		return nil
	}
	return &out
}

func (r recreateSpec) hostConfig(replaced map[string]string) *container.HostConfig {
	host := *r.in.HostConfig
	remap := func(mode string) string {
		if id, ok := strings.CutPrefix(mode, "container:"); ok && replaced[id] != "" {
			return "container:" + replaced[id]
		}
		return mode
	}
	host.NetworkMode = container.NetworkMode(remap(string(host.NetworkMode)))
	host.IpcMode = container.IpcMode(remap(string(host.IpcMode)))
	host.PidMode = container.PidMode(remap(string(host.PidMode)))
	host.VolumesFrom = slices.Clone(host.VolumesFrom)
	for i, v := range host.VolumesFrom {
		id, opts, hasOpts := strings.Cut(v, ":")
		if replaced[id] == "" {
			continue
		}
		host.VolumesFrom[i] = replaced[id]
		if hasOpts {
			host.VolumesFrom[i] += ":" + opts
		}
	}
	host.Links = slices.Clone(host.Links)
	for i, l := range host.Links {
		// Docker reports "/db:/web/alias" but expects "db:alias".
		if target, alias, ok := strings.Cut(l, ":"); ok {
			host.Links[i] = strings.TrimPrefix(target, "/") + ":" + alias[strings.LastIndex(alias, "/")+1:]
		}
	}
	host.Mounts = r.mounts()
	return &host
}

// mounts returns the configured mounts plus the anonymous volumes, which Docker would
// otherwise replace with empty ones.
func (r recreateSpec) mounts() []mount.Mount {
	out := slices.Clone(r.in.HostConfig.Mounts)
	for _, m := range r.in.Mounts {
		if m.Type != mount.TypeVolume || m.Name == "" {
			continue
		}
		if slices.ContainsFunc(r.in.HostConfig.Binds, func(b string) bool {
			parts := strings.Split(b, ":")
			return len(parts) > 1 && strings.TrimRight(parts[1], "/") == strings.TrimRight(m.Destination, "/")
		}) {
			continue
		}
		if i := slices.IndexFunc(out, func(c mount.Mount) bool {
			return strings.TrimRight(c.Target, "/") == strings.TrimRight(m.Destination, "/")
		}); i >= 0 {
			if out[i].Type == mount.TypeVolume && out[i].Source == "" {
				out[i].Source = m.Name
			}
			continue
		}
		out = append(out, mount.Mount{Type: mount.TypeVolume, Source: m.Name, Target: m.Destination, ReadOnly: !m.RW})
	}
	return out
}

// endpoint keeps the user's network settings and drops what Docker assigned.
func (r recreateSpec) endpoint(ep *network.EndpointSettings) *network.EndpointSettings {
	if ep == nil {
		return &network.EndpointSettings{}
	}
	c := ep.Copy()
	out := &network.EndpointSettings{
		IPAMConfig: c.IPAMConfig,
		Links:      c.Links,
		DriverOpts: c.DriverOpts,
		GwPriority: c.GwPriority,
		Aliases:    slices.DeleteFunc(c.Aliases, func(a string) bool { return a == shortID(r.in.ID) }),
	}
	if !macFromIP(ep) {
		out.MacAddress = slices.Clone(ep.MacAddress)
	}
	return out
}

// macFromIP reports whether Docker derived the MAC address from the IP address, as versions
// before 28 do. Keeping such an address could clash with a container that gets the IP later.
func macFromIP(ep *network.EndpointSettings) bool {
	if !ep.IPAddress.Is4() {
		return false
	}
	ip := ep.IPAddress.As4()
	return bytes.Equal(ep.MacAddress, append([]byte{0x02, 0x42}, ip[:]...))
}

// dependsOn reports whether c refers to other in a way that breaks when other is replaced.
func dependsOn(c, other *container.InspectResponse) bool {
	name := containerName(other)
	is := func(ref string) bool { return ref != "" && (ref == other.ID || ref == name) }
	h := c.HostConfig
	for _, mode := range []string{string(h.NetworkMode), string(h.IpcMode), string(h.PidMode)} {
		if ref, ok := strings.CutPrefix(mode, "container:"); ok && is(ref) {
			return true
		}
	}
	for _, v := range h.VolumesFrom {
		if ref, _, _ := strings.Cut(v, ":"); is(ref) {
			return true
		}
	}
	for _, l := range h.Links {
		if ref, _, _ := strings.Cut(l, ":"); is(strings.TrimPrefix(ref, "/")) {
			return true
		}
	}
	return false
}
