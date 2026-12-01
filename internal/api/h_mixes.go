package api

import (
	"net/http"

	"smplayer/internal/library"
	"smplayer/internal/mixes"
)

// --- curated playlists (精选歌单, built weekly by jobs.MixJob) ---

func (s *Server) mixList(w http.ResponseWriter, r *http.Request) {
	v, err := s.Lib.Mixes(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, v)
}

// mixOne is a curated playlist with its songs, most shared first, or
// shuffled with ?shuffle=1.
func (s *Server) mixOne(w http.ResponseWriter, r *http.Request) {
	m := mixes.Find(r.PathValue("id"))
	if m == nil {
		httpErr(w, http.StatusNotFound, "not found")
		return
	}
	ids, err := s.Lib.MixTrackIDs(r.Context(), uid(r), m, 0, r.URL.Query().Get("shuffle") == "1", 200)
	if err != nil {
		s.fail(w, err)
		return
	}
	ts, err := s.Lib.TracksByID(r.Context(), uid(r), ids)
	if err != nil {
		s.fail(w, err)
		return
	}
	info := library.MixInfo{ID: m.ID, Name: m.Name, Category: m.Category, Running: m.Running, NTracks: len(ts)}
	if all, err := s.Lib.Mixes(r.Context()); err == nil {
		for _, x := range all {
			if x.ID == m.ID {
				info = x
			}
		}
	}
	writeJSON(w, map[string]any{"mix": info, "tracks": ts})
}

func (s *Server) mixSources(w http.ResponseWriter, r *http.Request) {
	v, err := s.Lib.MixSources(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, v)
}
