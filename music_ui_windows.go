//go:build windows

package main

import "time"

type musicControl struct {
	enabled bool // Explicit opt-in for this session only; never written to disk.
	worker  *musicWorker
	dance   musicDance
	resume  time.Time
}

func (m *musicControl) sync(now time.Time, visible bool) {
	if w := m.worker; w != nil && w.stopping {
		select {
		case <-w.done:
			m.worker = nil
		default:
		}
	}
	if !m.enabled || !visible {
		m.dance = musicDance{}
		if m.worker != nil {
			m.worker.cancel()
		}
		return
	}
	if m.worker == nil {
		m.resume = now
		m.worker = startMusicWorker()
	}
}

func (m *musicControl) frame(now time.Time, interrupted bool) (pose, bool) {
	w := m.worker
	if !m.enabled || w == nil || w.stopping {
		return pose{}, false
	}
	if interrupted {
		m.dance = musicDance{}
		m.resume = now
		return pose{}, false
	}
	v := w.latest.Load()
	if v == nil || v.connection != musicListening {
		m.dance = musicDance{}
		return pose{}, false
	}
	if v.beat.at.IsZero() {
		// A new playback device cannot replay the former device's beat.
		m.dance = musicDance{}
	} else if v.beat.at.After(m.resume) {
		m.dance.take(v.beat, now)
	}
	return m.dance.frame(now)
}

func (m *musicControl) label(now time.Time) string {
	if m.worker == nil || m.worker.stopping {
		return "音乐律动 · 已暂停"
	}
	if s := m.worker.latest.Load(); s != nil {
		switch s.connection {
		case musicUnavailable:
			return "音乐律动 · 等待输出设备"
		case musicListening:
			if !m.dance.last.IsZero() && now.Sub(m.dance.last) <= musicHold {
				return "音乐律动 · 踩拍中"
			}
			return "音乐律动 · 等待节拍"
		}
	}
	return "音乐律动 · 正在连接"
}
