package home

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"zaiting/internal/auth"
	"zaiting/internal/media"
	"zaiting/internal/music"
	"zaiting/internal/output"
	"zaiting/internal/player"
)

// A single temporary output shares a queue across its members. It never goes
// into speakers.json or the device list used to bind voice listeners.
type playGroup struct {
	id             string
	origin         string
	originRevision uint64
	members        []string
	room           *player.Room
	sender         *media.Group
	demoLevels     map[string]int
}

func (g *playGroup) view(u profile) object {
	status := g.room.Status()
	status.Current.Owner = u.displayOwner(status.Current.Owner)
	levels := maps.Clone(g.demoLevels)
	if g.sender != nil {
		levels = g.sender.Levels()
		if status.Playing {
			status.Volume = media.MeanLevel(levels)
			if len(levels) < len(g.members) && status.Problem == "" {
				status.Problem = "部分音箱暂时断开，其他音箱继续播放"
			}
		}
	}
	return object{"id": g.id, "name": "全屋播放", "origin": g.origin, "members": g.members, "player": status, "levels": levels, "latestVoice": g.room.LatestVoice()}
}

func (a *App) canGroup() bool {
	return !a.cfg.PairOnly && (a.cfg.Demo || a.cfg.MiPlay.HasSender() || a.outputs.HasPairs())
}

func (a *App) available(ctx context.Context) ([]string, error) {
	if !a.canGroup() {
		return nil, media.ErrBridge
	}
	var ready []string
	var discoveryErr error
	if !a.cfg.Demo && a.cfg.MiPlay.HasSender() {
		c, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		ready, discoveryErr = a.cfg.MiPlay.Devices(c)
	}
	ids := []string{}
	a.mu.RLock()
	defer a.mu.RUnlock()
	for _, d := range a.speakers {
		if !a.removed(d.ID) && a.players[d.ID] != nil && (a.cfg.Demo || slices.Contains(ready, d.ID)) {
			ids = append(ids, d.ID)
		}
	}
	for _, d := range a.outputs.List() {
		if !a.removed(d.ID) && d.Online && !d.Standalone() && a.players[d.ID] != nil {
			ids = append(ids, d.ID)
		}
	}
	if len(ids) == 0 && discoveryErr != nil {
		return nil, discoveryErr
	}
	return ids, nil
}

var errChangedGroup = errors.New("播放组合已变化，请重新选择音箱")

type groupEdit struct {
	Group    string   `json:"group"`
	Source   string   `json:"source"`
	Origin   string   `json:"origin,omitempty"`
	Members  []string `json:"members"`
	Play     bool     `json:"play"`
	Revision uint64   `json:"revision"`
}

func (a *App) changeGroup(ctx context.Context, user string, edit groupEdit) error {
	if !a.canGroup() || edit.Members == nil || len(edit.Members) > 8 {
		return player.ErrInvalid
	}
	// Resolve additions only. Removing an offline speaker must not depend on
	// a fresh multicast response from the remaining members.
	a.mu.RLock()
	old := a.group
	a.mu.RUnlock()
	if old == nil && edit.Group != "" || old != nil && edit.Group != old.id {
		return errChangedGroup
	}
	var ready []string
	for i, id := range edit.Members {
		if id == "" || slices.Contains(edit.Members[:i], id) {
			return media.ErrGroup
		}
		if old != nil && slices.Contains(old.members, id) {
			continue
		}
		if ready == nil {
			var err error
			ready, err = a.available(ctx)
			if err != nil {
				return err
			}
		}
		if !slices.Contains(ready, id) {
			return media.ErrGroup
		}
	}
	a.routing.Lock()
	defer a.routing.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	a.mu.RLock()
	unchanged := old == a.group
	a.mu.RUnlock()
	if !unchanged {
		return errChangedGroup
	}
	if a.calibration != nil && len(edit.Members) > 0 {
		return errTesting
	}
	for _, id := range edit.Members {
		if err := a.conflict(id, old); err != nil {
			return err
		}
	}
	if len(edit.Members) == 0 {
		if old == nil {
			return errChangedGroup
		}
		return a.finishGroup(ctx, user, old)
	}

	var source *player.Room
	if old != nil {
		if edit.Source != old.id {
			return errChangedGroup
		}
		// An edit applies to the current session even if it advanced to the
		// next song or was paused while the picker was open.
		if len(old.members) == len(edit.Members) && ready == nil {
			return nil
		}
	} else {
		if edit.Origin == "" {
			edit.Origin = edit.Source
		}
		if !slices.Contains(edit.Members, edit.Source) || !slices.Contains(edit.Members, edit.Origin) {
			return player.ErrInvalid
		}
		source = a.room(edit.Source)
		if source == nil || source.Status().Revision != edit.Revision {
			return player.ErrChanged
		}
		if edit.Play && source.Status().Current.Song.ID == "" {
			return player.ErrNoSong
		}
	}
	var targets []*player.Room
	for _, id := range edit.Members {
		p := a.room(id)
		if p == nil {
			return errChangedGroup
		}
		targets = append(targets, p)
	}
	var paused []*player.Room
	// Restore only players we paused ourselves if preparation fails.
	committed := false
	defer func() {
		if committed {
			return
		}
		restore, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		for _, p := range paused {
			_ = p.Do(restore, user, player.Action{Kind: "resume"})
		}
	}()
	for i, p := range targets {
		if old != nil && slices.Contains(old.members, edit.Members[i]) {
			continue
		}
		if p.Status().Playing {
			if err := p.Do(ctx, user, player.Action{Kind: "pause"}); err != nil {
				return err
			}
			paused = append(paused, p)
		}
	}
	g := &playGroup{id: "group-" + auth.NewToken()[:16], members: slices.Clone(edit.Members)}
	if a.cfg.Demo {
		g.demoLevels = map[string]int{}
		for i, id := range g.members {
			level := targets[i].Status().Volume
			if old != nil {
				if v, ok := old.demoLevels[id]; ok {
					level = v
				}
			}
			g.demoLevels[id] = level
		}
	}
	if old != nil {
		// Rotate the control ID to reject stale edits from other screens, but
		// keep the same player, queue, diagnostics and playback clock.
		g.origin, g.originRevision = old.origin, old.originRevision
		g.room, g.sender = old.room, old.sender
		if g.sender != nil {
			if err := g.sender.ChangeMembers(ctx, g.members); err != nil {
				return err
			}
		} else if a.cfg.Demo {
			if err := g.room.Do(ctx, user, player.Action{Kind: "volume", Value: int64(media.MeanLevel(g.demoLevels))}); err != nil {
				return err
			}
		}
	} else {
		g.origin = edit.Origin
		seed := source.Snapshot()
		var device player.Device
		if a.cfg.Demo {
			seed.Volume = media.MeanLevel(g.demoLevels)
		} else {
			g.sender = a.cfg.MiPlay.Group(g.members, a.Resolve)
			device = g.sender
		}
		g.room = player.Shared(a.lib, device, seed)
		if edit.Play {
			if err := g.room.Do(ctx, user, player.Action{Kind: "resume"}); err != nil {
				return err
			}
		}
	}
	if i := slices.Index(g.members, g.origin); i >= 0 {
		g.originRevision = targets[i].Status().Revision
	}
	a.mu.Lock()
	if !a.hasMembers(g) {
		a.mu.Unlock()
		if g.sender != nil {
			if old == nil {
				g.sender.Release()
			} else {
				restore, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				if err := g.sender.ChangeMembers(restore, old.members); err != nil {
					a.dropGroup(nil)
				}
			}
		}
		return errChangedGroup
	}
	a.group = g
	a.mu.Unlock()
	committed = true
	return nil
}

// Only an explicit finish hands the live queue back. Shutdown, lost
// devices and account changes must never start an individual speaker.
// Caller holds routing, including through the single-speaker resume.
func (a *App) finishGroup(ctx context.Context, user string, g *playGroup) error {
	playing := g.room.Status().Playing
	if playing {
		if err := g.room.Do(ctx, user, player.Action{Kind: "pause"}); err != nil {
			return err
		}
	}
	target := a.room(g.origin)
	if target != nil {
		// A removed member may have started a separate listening session.
		status := target.Status()
		if !status.Playing && status.Revision == g.originRevision && a.conflict(g.origin, nil) == nil {
			levels := g.demoLevels
			if g.sender != nil {
				levels = g.sender.Levels()
			}
			volume := status.Volume
			if level, ok := levels[g.origin]; ok {
				volume = level
			}
			target.AdoptGroup(g.room.Snapshot(), volume)
			if playing {
				if err := target.Do(ctx, user, player.Action{Kind: "resume"}); err != nil {
					target.Notice("已保留全屋进度，续播失败：" + player.Message(err))
				}
			}
		}
	}
	a.mu.Lock()
	a.group = nil
	a.mu.Unlock()
	return nil
}

// Caller holds mu.
func (a *App) hasMembers(g *playGroup) bool {
	for _, id := range g.members {
		if a.removed(id) {
			return false
		}
		if a.outputs.Visible(id) && a.players[id] != nil {
			continue
		}
		if !slices.ContainsFunc(a.speakers, func(d speaker) bool { return d.ID == id }) {
			return false
		}
	}
	return true
}

func (a *App) action(ctx context.Context, id, user string, act player.Action) error {
	if !a.routing.TryRLock() {
		return player.ErrBusy
	}
	defer a.routing.RUnlock()
	a.mu.RLock()
	g := a.group
	a.mu.RUnlock()
	if g != nil && slices.Contains(g.members, id) {
		return errChangedGroup
	}
	if g != nil && g.id == id {
		if a.calibration != nil {
			return errTesting
		}
		for _, member := range g.members {
			if err := a.conflict(member, g); err != nil {
				return err
			}
		}
	} else if err := a.conflict(id, g); err != nil {
		return err
	}
	if a.outputs.Has(id) && (act.Kind == "resume" || act.Kind == "start" || act.Kind == "next" || act.Kind == "volume") {
		if _, online := a.outputs.Level(id, ""); !online {
			return output.ErrOffline
		}
	}
	p := a.room(id)
	if p == nil {
		return errChangedGroup
	}
	if g == nil || g.room != p || act.Kind != "volume" || !a.cfg.Demo {
		return p.Do(ctx, user, act)
	}
	if act.Value < 0 || act.Value > 100 || act.Source != "" && !slices.Contains(g.members, act.Source) {
		return player.ErrInvalid
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	levels := maps.Clone(g.demoLevels)
	for _, member := range g.members {
		if act.Source == "" || act.Source == member {
			levels[member] = int(act.Value)
		}
	}
	act.Value = int64(media.MeanLevel(levels))
	act.Source = ""
	if err := p.Do(ctx, user, act); err != nil {
		return err
	}
	g.demoLevels = levels
	return nil
}

func (a *App) voiceAction(ctx context.Context, d speaker, p *player.Room, user string, turn heard) error {
	source := p
	a.routing.RLock()
	defer a.routing.RUnlock()
	a.mu.RLock()
	if a.removed(d.ID) || !slices.Contains(a.speakers, d) {
		a.mu.RUnlock()
		return nil
	}
	g := a.group
	if g != nil && slices.Contains(g.members, d.ID) {
		p = g.room
	}
	a.mu.RUnlock()
	lag := time.Now().UnixMilli() - turn.stamp
	if ctx.Err() != nil || lag > 12500 {
		return nil
	}
	reject := func(err error) error {
		if !turn.volume {
			p.RejectVoice(ctx, user, turn.action, lag, err)
		}
		return err
	}
	if a.services != nil && a.services.For(user).Default() == "" {
		return reject(errors.New("请先在家庭设置里连接一个音乐平台"))
	}
	if err := a.conflict(d.ID, g); err != nil {
		return reject(err)
	}
	if g != nil && p == g.room && a.calibration != nil {
		return reject(errTesting)
	}
	if turn.volume {
		p.SpeakerVolume(ctx, time.UnixMilli(turn.stamp))
		return nil
	}
	err := p.VoiceFrom(ctx, source, user, turn.action, lag)
	if turn.retry && errors.Is(err, player.ErrBusy) {
		return reject(err)
	}
	return err
}

// A QQ login change must not interrupt a song playing through NetEase,
// or vice versa. Re-check the current song after any in-flight handoff.
func (a *App) revokeGroupProvider(identity, provider string) {
	a.routing.Lock()
	defer a.routing.Unlock()
	a.mu.RLock()
	g := a.group
	a.mu.RUnlock()
	if g != nil {
		it := g.room.Status().Current
		name, _, _ := music.SplitID(it.Song.ID)
		if name == provider && musicIdentity(it.Owner) == identity {
			a.dropGroup(nil)
		}
	}
}

func (a *App) endGroup(expected *playGroup) {
	a.routing.Lock()
	defer a.routing.Unlock()
	a.dropGroup(expected)
}

// Caller holds the routing lock.
func (a *App) dropGroup(expected *playGroup) {
	a.mu.Lock()
	g := a.group
	if expected != nil && (expected != g || a.hasMembers(g)) {
		a.mu.Unlock()
		return
	}
	a.group = nil
	a.mu.Unlock()
	if g != nil && g.sender != nil {
		g.sender.Release()
	}
}

func (a *App) runGroup(ctx context.Context) {
	t := time.NewTicker(600 * time.Millisecond)
	defer t.Stop()
	defer func() {
		a.routing.Lock()
		defer a.routing.Unlock()
		a.stopTest("")
		a.dropGroup(nil)
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if !a.routing.TryRLock() {
				continue
			}
			a.mu.RLock()
			g := a.group
			ok := g == nil || a.hasMembers(g)
			a.mu.RUnlock()
			if g != nil && ok {
				g.room.Tick(ctx)
			}
			a.routing.RUnlock()
			if !ok {
				a.endGroup(g)
			}
		}
	}
}
