package dockerengine

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	dockerclient "github.com/moby/moby/client"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// A prune preview lists exactly what the matching prune would remove, with the
// space each item holds, so the user sees the blast radius before confirming.
// Every preview costs a fixed number of daemon calls, never one per item.

// PrunableColumns are the columns of every prune preview table.
func PrunableColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "name", Label: "Name", Sortable: true},
		{Key: "detail", Label: "Detail"},
		{Key: "size", Label: "Size", Type: plugin.ColumnBytes, Sortable: true},
		{Key: "createdAt", Label: "Created", Type: plugin.ColumnRelativeTime, Sortable: true},
	}
}

func prunableRow(kind, id, name, detail string, size int64, created string) Row {
	return Row{
		"id":        id,
		"name":      name,
		"detail":    detail,
		"size":      size,
		"createdAt": created,
		"ref":       plugin.ResourceIdentity{Kind: kind, Name: name, UID: id},
	}
}

func pageBySize(rc *plugin.RequestContext, rows []Row) (any, error) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, _ := rows[i]["size"].(int64)
		b, _ := rows[j]["size"].(int64)
		return a > b
	})
	return PageRows(rc, rows)
}

func isStoppedState(state container.ContainerState) bool {
	switch state {
	case container.StateRunning, container.StatePaused, container.StateRestarting, container.StateRemoving:
		return false
	}
	return true
}

// PrunableContainers previews `container prune`: every stopped container and
// the writable-layer size it frees.
func PrunableContainers(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	res, err := s.cli.ContainerList(rc.Ctx, dockerclient.ContainerListOptions{All: true, Size: true})
	if err != nil {
		return nil, DockerErr(err)
	}
	rows := []Row{}
	for _, c := range res.Items {
		if !isStoppedState(c.State) {
			continue
		}
		name := firstName(c.Names, shortID(c.ID))
		rows = append(rows, prunableRow("container", c.ID, name, c.Image+" · "+c.Status, c.SizeRw, unixTime(c.Created)))
	}
	return pageBySize(rc, rows)
}

func pruneAll(rc *plugin.RequestContext) bool { return boolParam(rc.Params(), "all", false) }

// PrunableImages previews `image prune`: dangling images, or with all=true
// every image no container uses.
func PrunableImages(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	rows, err := prunableImages(rc.Ctx, s, pruneAll(rc))
	if err != nil {
		return nil, DockerErr(err)
	}
	return pageBySize(rc, rows)
}

func prunableImages(ctx context.Context, s *Session, all bool) ([]Row, error) {
	images, err := s.cli.ImageList(ctx, dockerclient.ImageListOptions{})
	if err != nil {
		return nil, err
	}
	used := map[string]bool{}
	if all {
		cs, err := s.cli.ContainerList(ctx, dockerclient.ContainerListOptions{All: true})
		if err != nil {
			return nil, err
		}
		for _, c := range cs.Items {
			used[c.ImageID] = true
		}
	}
	rows := []Row{}
	for _, img := range images.Items {
		repo, tags := imageRepoTags(img.RepoTags)
		dangling := repo == ""
		if !dangling && (!all || used[img.ID] || img.Containers > 0) {
			continue
		}
		name := repo
		if dangling {
			name = "<none> " + shortID(img.ID)
		} else if tags != "" {
			name = repo + ":" + tags
		}
		rows = append(rows, prunableRow("image", img.ID, name, shortID(img.ID), img.Size, unixTime(img.Created)))
	}
	return rows, nil
}

// PrunableVolumes previews the volume sweep: every volume no container mounts.
func PrunableVolumes(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	rows, err := prunableVolumes(rc.Ctx, s)
	if err != nil {
		return nil, DockerErr(err)
	}
	return pageBySize(rc, rows)
}

func prunableVolumes(ctx context.Context, s *Session) ([]Row, error) {
	res, err := s.cli.VolumeList(ctx, dockerclient.VolumeListOptions{})
	if err != nil {
		return nil, err
	}
	refs, err := volumeRefCache.Refresh(s, func() (volumeRefs, error) { return loadVolumeRefs(ctx, s) })
	if err != nil {
		return nil, err
	}
	sizes := volumeSizes(ctx, s)
	rows := []Row{}
	for _, v := range res.Items {
		if refs.count(v.Name) > 0 {
			continue
		}
		size, ok := sizes[v.Name]
		if !ok {
			size = -1
		}
		detail := v.Driver
		if project := v.Labels[ComposeProjectLabel]; project != "" {
			detail += " · " + project
		}
		rows = append(rows, prunableRow("volume", v.Name, v.Name, detail, size, v.CreatedAt))
	}
	return rows, nil
}

// builtinNetworks are created by the engine and never pruned.
var builtinNetworks = map[string]bool{"bridge": true, "host": true, "none": true, "podman": true}

// PrunableNetworks previews `network prune`: local custom networks no
// container is attached to.
func PrunableNetworks(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	nets, err := s.cli.NetworkList(rc.Ctx, dockerclient.NetworkListOptions{})
	if err != nil {
		return nil, DockerErr(err)
	}
	cs, err := s.cli.ContainerList(rc.Ctx, dockerclient.ContainerListOptions{All: true})
	if err != nil {
		return nil, DockerErr(err)
	}
	attached := attachedNetworks(cs.Items)
	rows := []Row{}
	for _, n := range nets.Items {
		if !prunableNetwork(n, attached) {
			continue
		}
		rows = append(rows, prunableRow("network", n.ID, n.Name, n.Driver, 0, n.Created.UTC().Format(time.RFC3339)))
	}
	return PageRows(rc, rows)
}

func attachedNetworks(items []container.Summary) map[string]bool {
	attached := map[string]bool{}
	for _, c := range items {
		if c.NetworkSettings == nil {
			continue
		}
		for name, ep := range c.NetworkSettings.Networks {
			attached[name] = true
			if ep != nil && ep.NetworkID != "" {
				attached[ep.NetworkID] = true
			}
		}
	}
	return attached
}

func prunableNetwork(n network.Summary, attached map[string]bool) bool {
	if builtinNetworks[n.Name] || n.Ingress || (n.Scope != "" && n.Scope != "local") {
		return false
	}
	return !attached[n.ID] && !attached[n.Name]
}

// PruneVolumes removes every volume the preview lists, one by one, so the
// sweep matches what the user reviewed on Docker and Podman alike (their
// native prune disagrees on whether named volumes count).
func PruneVolumes(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	rows, err := prunableVolumes(rc.Ctx, s)
	if err != nil {
		return nil, DockerErr(err)
	}
	var (
		deleted   int
		reclaimed uint64
		failures  []string
	)
	for _, r := range rows {
		name, _ := r["name"].(string)
		if _, err := s.cli.VolumeRemove(rc.Ctx, name, dockerclient.VolumeRemoveOptions{}); err != nil {
			failures = append(failures, name+": "+plugin.UserMessage(DockerErr(err)))
			continue
		}
		deleted++
		if size, _ := r["size"].(int64); size > 0 {
			reclaimed += uint64(size)
		}
	}
	volumeRefCache.Invalidate(s)
	if len(failures) > 0 && deleted == 0 {
		return nil, fmt.Errorf("%w: %s", plugin.ErrConflict, strings.Join(failures, "; "))
	}
	return PruneResult{OK: true, Deleted: deleted, SpaceReclaimed: reclaimed}, nil
}
