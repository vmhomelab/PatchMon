package store

import (
	"context"
	"slices"

	"github.com/PatchMon/PatchMon/server-source-code/internal/db"
	"github.com/PatchMon/PatchMon/server-source-code/internal/models"
)

const (
	containerUpdateTimeout    = 60 * 60
	maxContainerUpdateTimeout = 6 * 60 * 60
)

// ContainerUpdateTimeout is the time limit in seconds for each of count updates started on a
// host together. An agent replaces one container at a time, so the others wait.
func ContainerUpdateTimeout(count int) int32 {
	return int32(min(max(count, 1)*containerUpdateTimeout, maxContainerUpdateTimeout))
}

// ContainerUpdatable reports whether an update is known for a container with this status.
func ContainerUpdatable(status string) bool {
	return status == ImageStatusUpdateAvailable || status == ImageStatusRecreateNeeded
}

// ContainersByIDs returns containers with their update status, ordered by host and name.
func (s *DockerStore) ContainersByIDs(ctx context.Context, ids []string) ([]models.DockerContainer, error) {
	q := s.db.DB(ctx).Queries
	rows, err := q.GetContainersByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := convertContainers(rows)
	return out, annotateContainers(ctx, q, out)
}

func annotateAutoUpdates(ctx context.Context, q *db.Queries, containers []models.DockerContainer) error {
	hosts := make([]string, 0, len(containers))
	for _, c := range containers {
		hosts = append(hosts, c.HostID)
	}
	slices.Sort(hosts)
	hosts = slices.Compact(hosts)
	if len(hosts) == 0 {
		return nil
	}
	rows, err := q.ListContainerAutoUpdatesByHosts(ctx, hosts)
	if err != nil || len(rows) == 0 {
		return err
	}
	type key struct{ host, name string }
	failed := make(map[key]string, len(rows))
	for _, r := range rows {
		failed[key{r.HostID, r.ContainerName}] = r.FailedImageID
	}
	for i := range containers {
		c := &containers[i]
		image, on := failed[key{c.HostID, c.Name}]
		c.AutoUpdate, c.AutoUpdateFailed = on, image != ""
	}
	return nil
}

// AutoUpdatedContainer is a container that is updated automatically.
type AutoUpdatedContainer struct {
	models.DockerContainer
	HostName      string
	ApiID         string
	FailedImageID string
}

// AutoUpdatedContainers returns the containers to update automatically that exist now.
func (s *DockerStore) AutoUpdatedContainers(ctx context.Context) ([]AutoUpdatedContainer, error) {
	q := s.db.DB(ctx).Queries
	rows, err := q.ListAutoUpdatedContainers(ctx)
	if err != nil {
		return nil, err
	}
	containers := make([]models.DockerContainer, len(rows))
	for i, r := range rows {
		containers[i] = dbDockerContainerToModel(r.DockerContainer)
	}
	if err := annotateContainers(ctx, q, containers); err != nil {
		return nil, err
	}
	out := make([]AutoUpdatedContainer, len(rows))
	for i, r := range rows {
		out[i] = AutoUpdatedContainer{DockerContainer: containers[i], HostName: r.HostName, ApiID: r.ApiID, FailedImageID: r.FailedImageID}
	}
	return out, nil
}

// HasActiveContainerUpdate reports whether an update of the container waits or runs.
func (s *HostCommandsStore) HasActiveContainerUpdate(ctx context.Context, hostID, containerName string) (bool, error) {
	if err := s.failStale(ctx); err != nil {
		return false, err
	}
	return s.db.DB(ctx).Queries.HasActiveContainerUpdate(ctx, db.HasActiveContainerUpdateParams{HostID: hostID, ContainerName: containerName})
}
