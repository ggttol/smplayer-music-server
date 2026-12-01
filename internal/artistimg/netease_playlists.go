package artistimg

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// NeteasePlaylist is a public NetEase playlist found by keyword.
type NeteasePlaylist struct {
	ID     int64
	Name   string
	Tracks int
	Plays  int64
}

// NeteasePlaylists searches public playlists by keyword (first page, NetEase's
// own relevance order).
func (f *Finder) NeteasePlaylists(ctx context.Context, keyword string, limit int) ([]NeteasePlaylist, error) {
	var j struct {
		Code   int `json:"code"`
		Result struct {
			Playlists []struct {
				ID         int64  `json:"id"`
				Name       string `json:"name"`
				TrackCount int    `json:"trackCount"`
				PlayCount  int64  `json:"playCount"`
			} `json:"playlists"`
		} `json:"result"`
	}
	q := url.Values{"s": {keyword}, "type": {"1000"}, "limit": {strconv.Itoa(limit)}, "offset": {"0"}}
	if err := f.getJSON(ctx, "https://music.163.com/api/search/get?"+q.Encode(), "https://music.163.com/", &j); err != nil {
		return nil, err
	}
	if j.Code != 200 {
		return nil, fmt.Errorf("netease playlist search: code %d", j.Code)
	}
	out := make([]NeteasePlaylist, 0, len(j.Result.Playlists))
	for _, p := range j.Result.Playlists {
		out = append(out, NeteasePlaylist{ID: p.ID, Name: p.Name, Tracks: p.TrackCount, Plays: p.PlayCount})
	}
	return out, nil
}

// NeteasePlaylistTrackIDs lists the song ids of a public playlist.
func (f *Finder) NeteasePlaylistTrackIDs(ctx context.Context, id int64) ([]int64, error) {
	var j struct {
		Code     int `json:"code"`
		Playlist struct {
			TrackIDs []struct {
				ID int64 `json:"id"`
			} `json:"trackIds"`
		} `json:"playlist"`
	}
	u := fmt.Sprintf("https://music.163.com/api/v6/playlist/detail?id=%d&n=1000", id)
	if err := f.getJSON(ctx, u, "https://music.163.com/", &j); err != nil {
		return nil, err
	}
	if j.Code != 200 {
		return nil, fmt.Errorf("netease playlist %d: code %d", id, j.Code)
	}
	out := make([]int64, 0, len(j.Playlist.TrackIDs))
	for _, t := range j.Playlist.TrackIDs {
		out = append(out, t.ID)
	}
	return out, nil
}

// NeteaseSong is a song's title and artist names.
type NeteaseSong struct {
	Name    string
	Artists []string
}

// NeteaseSongs looks songs up by id (up to 200 per call).
func (f *Finder) NeteaseSongs(ctx context.Context, ids []int64) ([]NeteaseSong, error) {
	var j struct {
		Code  int `json:"code"`
		Songs []struct {
			Name    string `json:"name"`
			Artists []struct {
				Name string `json:"name"`
			} `json:"artists"`
		} `json:"songs"`
	}
	s := make([]string, len(ids))
	for i, id := range ids {
		s[i] = strconv.FormatInt(id, 10)
	}
	u := "https://music.163.com/api/song/detail?ids=" + url.QueryEscape("["+strings.Join(s, ",")+"]")
	if err := f.getJSON(ctx, u, "https://music.163.com/", &j); err != nil {
		return nil, err
	}
	if j.Code != 200 {
		return nil, fmt.Errorf("netease song detail: code %d", j.Code)
	}
	out := make([]NeteaseSong, 0, len(j.Songs))
	for _, x := range j.Songs {
		song := NeteaseSong{Name: x.Name}
		for _, a := range x.Artists {
			song.Artists = append(song.Artists, a.Name)
		}
		out = append(out, song)
	}
	return out, nil
}

// NeteaseCategoryPlaylists lists the hot playlists of a NetEase playlist
// category (歌单广场 tag such as 运动, 治愈, 粤语).
func (f *Finder) NeteaseCategoryPlaylists(ctx context.Context, tag string, limit int) ([]NeteasePlaylist, error) {
	var j struct {
		Code      int `json:"code"`
		Playlists []struct {
			ID         int64  `json:"id"`
			Name       string `json:"name"`
			TrackCount int    `json:"trackCount"`
			PlayCount  int64  `json:"playCount"`
		} `json:"playlists"`
	}
	q := url.Values{"cat": {tag}, "order": {"hot"}, "limit": {strconv.Itoa(limit)}, "offset": {"0"}}
	if err := f.getJSON(ctx, "https://music.163.com/api/playlist/list?"+q.Encode(), "https://music.163.com/", &j); err != nil {
		return nil, err
	}
	if j.Code != 200 {
		return nil, fmt.Errorf("netease category %s: code %d", tag, j.Code)
	}
	out := make([]NeteasePlaylist, 0, len(j.Playlists))
	for _, p := range j.Playlists {
		out = append(out, NeteasePlaylist{ID: p.ID, Name: p.Name, Tracks: p.TrackCount, Plays: p.PlayCount})
	}
	return out, nil
}
