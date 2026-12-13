package dockerengine

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	dockerclient "github.com/moby/moby/client"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// A prune preview lists exactly what the matching prune would remove, with the
// space each item holds, so the user sees the blast radius before confirming.
// The prune then removes only the ids the user confirmed, and only those that
// still qualify, one by one: nothing that became prunable during the review is
// touched. Every preview and prune lists once, never inspecting per item.

// sweep is what a prune may remove right now: the qualifying rows by id, and
// the name of every id that exists at all, to tell "now in use" from "gone".
type sweep struct {
	eligible map[string]Row
	exists   map[string]string
}

func newSweep() sweep { return sweep{eligible: map[string]Row{}, exists: map[string]string{}} }

// rows lists the eligible items in natural name order (rv-2 before rv-10),
// ties broken by id. The order is total, so equal sizes page the same way on
// every request and a multi-page preview never repeats or drops an item.
func (w sweep) rows() []Row {
	rows := make([]Row, 0, len(w.eligible))
	for _, r := range w.eligible {
		rows = append(rows, r)
	}
	slices.SortFunc(rows, func(a, b Row) int {
		return cmp.Or(
			naturalCompare(a["name"].(string), b["name"].(string)),
			strings.Compare(a["id"].(string), b["id"].(string)),
		)
	})
	return rows
}

func (w sweep) add(kind, id, name, detail string, size int64, created string) {
	w.eligible[id] = Row{
		"id":          id,
		"name":        name,
		"detail":      detail,
		"size":        size,
		"createdAt":   created,
		plugin.RowRef: plugin.ResourceIdentity{Kind: kind, Name: name, UID: id},
	}
}

// PruneResult reports a prune per confirmed item, plus the space it freed.
type PruneResult struct {
	plugin.PreviewOutcome
	SpaceReclaimed uint64 `json:"spaceReclaimed"`
}

// pruneListed removes each confirmed id that is still in the sweep and skips
// the rest, saying why: notEligible for one that exists but no longer
// qualifies, "no longer exists" for one that is gone.
func pruneListed(rc *plugin.RequestContext, w sweep, notEligible string, remove func(ctx context.Context, id string) error) (any, error) {
	ids, err := plugin.PreviewIDs(rc)
	if err != nil {
		return nil, err
	}
	res := PruneResult{PreviewOutcome: plugin.PreviewOutcome{Done: []string{}}}
	for _, id := range ids {
		row, ok := w.eligible[id]
		if !ok {
			reason := "no longer exists"
			if _, found := w.exists[id]; found {
				reason = notEligible
			}
			res.Skipped = append(res.Skipped, plugin.PreviewSkip{ID: id, Name: w.exists[id], Reason: reason})
			continue
		}
		name, _ := row["name"].(string)
		if err := remove(rc.Ctx, id); err != nil {
			res.Skipped = append(res.Skipped, plugin.PreviewSkip{ID: id, Name: name, Reason: plugin.UserMessage(DockerErr(err))})
			continue
		}
		res.Done = append(res.Done, name)
		if size, _ := row["size"].(int64); size > 0 {
			res.SpaceReclaimed += uint64(size)
		}
	}
	res.OK = len(res.Done) > 0
	plugin.AuditPreview(rc, ids, res.PreviewOutcome)
	return res, nil
}

func pageBySize(rc *plugin.RequestContext, rows []Row) (any, error) {
	// The size sort is stable, so equal sizes keep rows()'s natural order.
	return plugin.PageRows(rc, rows, plugin.SortKey{Field: "size", Desc: true})
}

func isStoppedState(state container.ContainerState) bool {
	switch state {
	case container.StateRunning, container.StatePaused, container.StateRestarting, container.StateRemoving:
		return false
	}
	return true
}

func containerSweep(ctx context.Context, s *Session) (sweep, error) {
	res, err := s.cli.ContainerList(ctx, dockerclient.ContainerListOptions{All: true, Size: true})
	if err != nil {
		return sweep{}, err
	}
	w := newSweep()
	for _, c := range res.Items {
		name := firstName(c.Names, shortID(c.ID))
		w.exists[c.ID] = name
		if isStoppedState(c.State) {
			w.add("container", c.ID, name, c.Image+" · "+c.Status, c.SizeRw, unixTime(c.Created))
		}
	}
	return w, nil
}

// PrunableContainers previews the container prune: every stopped container
// and the writable-layer size it frees.
func PrunableContainers(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	w, err := containerSweep(rc.Ctx, s)
	if err != nil {
		return nil, DockerErr(err)
	}
	return pageBySize(rc, w.rows())
}

// PruneContainers removes the confirmed containers that are still stopped.
func PruneContainers(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	w, err := containerSweep(rc.Ctx, s)
	if err != nil {
		return nil, DockerErr(err)
	}
	return pruneListed(rc, w, "now running", func(ctx context.Context, id string) error {
		_, err := s.cli.ContainerRemove(ctx, id, dockerclient.ContainerRemoveOptions{})
		return err
	})
}

func pruneAll(rc *plugin.RequestContext) bool { return boolParam(rc.Params(), "all", false) }

func imageSweep(ctx context.Context, s *Session, all bool) (sweep, error) {
	images, err := s.cli.ImageList(ctx, dockerclient.ImageListOptions{})
	if err != nil {
		return sweep{}, err
	}
	used := map[string]bool{}
	if all {
		cs, err := s.cli.ContainerList(ctx, dockerclient.ContainerListOptions{All: true})
		if err != nil {
			return sweep{}, err
		}
		for _, c := range cs.Items {
			used[c.ImageID] = true
		}
	}
	w := newSweep()
	for _, img := range images.Items {
		repo, tags := imageRepoTags(img.RepoTags)
		dangling := repo == ""
		name := repo
		if dangling {
			name = "<none> " + shortID(img.ID)
		} else if tags != "" {
			name = repo + ":" + tags
		}
		w.exists[img.ID] = name
		if !dangling && (!all || used[img.ID] || img.Containers > 0) {
			continue
		}
		w.add("image", img.ID, name, shortID(img.ID), img.Size, unixTime(img.Created))
	}
	return w, nil
}

// PrunableImages previews the image prune: dangling images, or with all=true
// every image no container uses.
func PrunableImages(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	w, err := imageSweep(rc.Ctx, s, pruneAll(rc))
	if err != nil {
		return nil, DockerErr(err)
	}
	return pageBySize(rc, w.rows())
}

// PruneImages removes the confirmed images that still qualify, untagged
// children included, never forcing one a container has started to use.
func PruneImages(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	w, err := imageSweep(rc.Ctx, s, pruneAll(rc))
	if err != nil {
		return nil, DockerErr(err)
	}
	return pruneListed(rc, w, "now in use or tagged", func(ctx context.Context, id string) error {
		_, err := s.cli.ImageRemove(ctx, id, dockerclient.ImageRemoveOptions{PruneChildren: true})
		return err
	})
}

func volumeSweep(ctx context.Context, s *Session) (sweep, error) {
	res, err := s.cli.VolumeList(ctx, dockerclient.VolumeListOptions{})
	if err != nil {
		return sweep{}, err
	}
	refs, err := volumeRefCache.Refresh(s, func() (volumeRefs, error) { return loadVolumeRefs(ctx, s) })
	if err != nil {
		return sweep{}, err
	}
	sizes := volumeSizes(ctx, s)
	w := newSweep()
	for _, v := range res.Items {
		w.exists[v.Name] = v.Name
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
		w.add("volume", v.Name, v.Name, detail, size, v.CreatedAt)
	}
	return w, nil
}

// PrunableVolumes previews the volume sweep: every volume no container
// mounts, named ones included (Docker and Podman disagree on that natively).
func PrunableVolumes(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	w, err := volumeSweep(rc.Ctx, s)
	if err != nil {
		return nil, DockerErr(err)
	}
	return pageBySize(rc, w.rows())
}

// PruneVolumes removes the confirmed volumes that no container mounts yet.
func PruneVolumes(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	volumeRefCache.Invalidate(s)
	w, err := volumeSweep(rc.Ctx, s)
	if err != nil {
		return nil, DockerErr(err)
	}
	defer volumeRefCache.Invalidate(s)
	return pruneListed(rc, w, "now in use", func(ctx context.Context, id string) error {
		_, err := s.cli.VolumeRemove(ctx, id, dockerclient.VolumeRemoveOptions{})
		return err
	})
}

// builtinNetworks are created by the engine and never pruned.
var builtinNetworks = map[string]bool{"bridge": true, "host": true, "none": true, "podman": true}

func networkSweep(ctx context.Context, s *Session) (sweep, error) {
	nets, err := s.cli.NetworkList(ctx, dockerclient.NetworkListOptions{})
	if err != nil {
		return sweep{}, err
	}
	cs, err := s.cli.ContainerList(ctx, dockerclient.ContainerListOptions{All: true})
	if err != nil {
		return sweep{}, err
	}
	attached := attachedNetworks(cs.Items)
	w := newSweep()
	for _, n := range nets.Items {
		w.exists[n.ID] = n.Name
		if prunableNetwork(n, attached) {
			w.add("network", n.ID, n.Name, n.Driver, 0, n.Created.UTC().Format(time.RFC3339))
		}
	}
	return w, nil
}

// PrunableNetworks previews the network prune: local custom networks no
// container is attached to.
func PrunableNetworks(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	w, err := networkSweep(rc.Ctx, s)
	if err != nil {
		return nil, DockerErr(err)
	}
	return plugin.PageRows(rc, w.rows())
}

// PruneNetworks removes the confirmed networks no container has joined since.
func PruneNetworks(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	w, err := networkSweep(rc.Ctx, s)
	if err != nil {
		return nil, DockerErr(err)
	}
	return pruneListed(rc, w, "now in use", func(ctx context.Context, id string) error {
		_, err := s.cli.NetworkRemove(ctx, id, dockerclient.NetworkRemoveOptions{})
		return err
	})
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
