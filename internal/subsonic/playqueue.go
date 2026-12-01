package subsonic

import (
	"encoding/json"
	"fmt"
	"strings"

	"smplayer/internal/store"
	"time"
)

// 播放队列和网页的“接着听”用同一份记录（player_state，网页格式）：
// 在 App 里放到一半，打开网页能接着放；反过来也一样。

// webSnapshot 是网页 /api/player 存的格式
type webSnapshot struct {
	IDs      []int64 `json:"ids"`
	Index    int     `json:"index"`
	Position float64 `json:"position"` // 秒
	Mode     string  `json:"mode"`
	At       float64 `json:"at"` // 毫秒时间戳
	// By 是存队列的 Subsonic 客户端（c 参数）；网页自己存的没有这个字段
	By string `json:"by,omitempty"`
}

// queueToSnapshot：Subsonic 的 savePlayQueue 参数转成网页格式；mode 沿用原来的
func queueToSnapshot(ids []string, current string, positionMs int64, prevMode string, nowMs float64) webSnapshot {
	s := webSnapshot{IDs: []int64{}, Position: float64(positionMs) / 1000, Mode: prevMode, At: nowMs}
	if s.Mode == "" {
		s.Mode = "order"
	}
	for _, v := range ids {
		if k, id := parseID(v); k == "tr" && id > 0 {
			if v == current {
				s.Index = len(s.IDs)
			}
			s.IDs = append(s.IDs, id)
		}
	}
	return s
}

func (h *Handler) savePlayQueue(q *req) {
	ctx := q.r.Context()
	var prev webSnapshot
	var raw string
	if h.S.DB.QueryRowContext(ctx, `SELECT state FROM player_state WHERE user_id=?`, q.u.ID).Scan(&raw) == nil {
		json.Unmarshal([]byte(raw), &prev)
	}
	pos := int64(q.i("position", 0))
	snap := queueToSnapshot(q.all("id"), q.p("current"), pos, prev.Mode, float64(time.Now().UnixMilli()))
	snap.By = q.p("c")
	if len(snap.IDs) == 0 {
		h.ok(q, nil)
		return
	}
	b, _ := json.Marshal(snap)
	if _, err := h.S.DB.ExecContext(ctx, `INSERT INTO player_state(user_id, state, updated_at) VALUES(?,?,?)
		ON CONFLICT(user_id) DO UPDATE SET state=excluded.state, updated_at=excluded.updated_at`, q.u.ID, string(b), store.Now()); err != nil {
		h.fail(q, 0, err.Error())
		return
	}
	h.ok(q, nil)
}

func (h *Handler) getPlayQueue(q *req) {
	ctx := q.r.Context()
	pq := &PlayQueue{Username: q.u.Username, Changed: store.Now(), ChangedBy: "music", Entries: []Child{}}
	var raw, at string
	if h.S.DB.QueryRowContext(ctx, `SELECT state, updated_at FROM player_state WHERE user_id=?`, q.u.ID).Scan(&raw, &at) == nil {
		var s webSnapshot
		if json.Unmarshal([]byte(raw), &s) == nil && len(s.IDs) > 0 {
			ids := s.IDs
			if len(ids) > 1000 {
				ids = ids[:1000]
			}
			ph := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
			args := make([]any, len(ids))
			for i, id := range ids {
				args[i] = id
			}
			ts, _ := h.Lib.QueryTracks(ctx, q.u.ID, "WHERE t.id IN ("+ph+")", args...)
			byID := map[int64]int{}
			for i, t := range ts {
				byID[t.ID] = i
			}
			kids := h.children(ctx, q.u.ID, ts)
			for _, id := range ids {
				if i, ok := byID[id]; ok {
					pq.Entries = append(pq.Entries, kids[i])
				}
			}
			if s.Index >= 0 && s.Index < len(s.IDs) {
				pq.Current = fmt.Sprintf("tr-%d", s.IDs[s.Index])
			}
			pq.Position = int64(s.Position * 1000)
			pq.Changed = at
			// 谁最后存的：App 存的是它的客户端名，网页存的没有（以前一律写 music，App 认不出是不是自己存的）
			pq.ChangedBy = s.By
			if pq.ChangedBy == "" {
				pq.ChangedBy = "网页"
			}
		}
	}
	h.ok(q, func(r *Response) { r.PlayQueue = pq })
}
