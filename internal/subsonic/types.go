package subsonic

import "encoding/xml"

// Response mirrors subsonic-response; struct tags serve both XML (attributes)
// and JSON encodings.
type Response struct {
	XMLName       xml.Name `xml:"subsonic-response" json:"-"`
	Xmlns         string   `xml:"xmlns,attr" json:"-"`
	Status        string   `xml:"status,attr" json:"status"`
	Version       string   `xml:"version,attr" json:"version"`
	Type          string   `xml:"type,attr" json:"type"`
	ServerVersion string   `xml:"serverVersion,attr" json:"serverVersion"`
	OpenSubsonic  bool     `xml:"openSubsonic,attr" json:"openSubsonic"`

	Error                  *Error            `xml:"error,omitempty" json:"error,omitempty"`
	License                *License          `xml:"license,omitempty" json:"license,omitempty"`
	MusicFolders           *MusicFolders     `xml:"musicFolders,omitempty" json:"musicFolders,omitempty"`
	Indexes                *Indexes          `xml:"indexes,omitempty" json:"indexes,omitempty"`
	Directory              *Directory        `xml:"directory,omitempty" json:"directory,omitempty"`
	Artists                *Artists          `xml:"artists,omitempty" json:"artists,omitempty"`
	Artist                 *ArtistFull       `xml:"artist,omitempty" json:"artist,omitempty"`
	ArtistInfo2            *ArtistInfo       `xml:"artistInfo2,omitempty" json:"artistInfo2,omitempty"`
	ArtistInfo             *ArtistInfo       `xml:"artistInfo,omitempty" json:"artistInfo,omitempty"`
	AlbumInfo              *AlbumInfo        `xml:"albumInfo,omitempty" json:"albumInfo,omitempty"`
	Album                  *AlbumFull        `xml:"album,omitempty" json:"album,omitempty"`
	Song                   *Child            `xml:"song,omitempty" json:"song,omitempty"`
	AlbumList2             *AlbumList        `xml:"albumList2,omitempty" json:"albumList2,omitempty"`
	AlbumList              *DirList          `xml:"albumList,omitempty" json:"albumList,omitempty"`
	RandomSongs            *Songs            `xml:"randomSongs,omitempty" json:"randomSongs,omitempty"`
	Mixes                  *Mixes            `xml:"mixes,omitempty" json:"mixes,omitempty"`
	MixSongs               *Songs            `xml:"mixSongs,omitempty" json:"mixSongs,omitempty"`
	DailySongs             *Songs            `xml:"dailySongs,omitempty" json:"dailySongs,omitempty"`
	MixSources             *MixSources       `xml:"mixSources,omitempty" json:"mixSources,omitempty"`
	SongsByGenre           *Songs            `xml:"songsByGenre,omitempty" json:"songsByGenre,omitempty"`
	TopSongs               *Songs            `xml:"topSongs,omitempty" json:"topSongs,omitempty"`
	SimilarSongs2          *Songs            `xml:"similarSongs2,omitempty" json:"similarSongs2,omitempty"`
	SimilarSongs           *Songs            `xml:"similarSongs,omitempty" json:"similarSongs,omitempty"`
	SearchResult3          *SearchResult3    `xml:"searchResult3,omitempty" json:"searchResult3,omitempty"`
	SearchResult2          *SearchResult2    `xml:"searchResult2,omitempty" json:"searchResult2,omitempty"`
	Starred2               *Starred2         `xml:"starred2,omitempty" json:"starred2,omitempty"`
	Starred                *Starred          `xml:"starred,omitempty" json:"starred,omitempty"`
	Playlists              *Playlists        `xml:"playlists,omitempty" json:"playlists,omitempty"`
	Playlist               *PlaylistFull     `xml:"playlist,omitempty" json:"playlist,omitempty"`
	Lyrics                 *Lyrics           `xml:"lyrics,omitempty" json:"lyrics,omitempty"`
	LyricsList             *LyricsList       `xml:"lyricsList,omitempty" json:"lyricsList,omitempty"`
	Genres                 *Genres           `xml:"genres,omitempty" json:"genres,omitempty"`
	User                   *User             `xml:"user,omitempty" json:"user,omitempty"`
	ScanStatus             *ScanStatus       `xml:"scanStatus,omitempty" json:"scanStatus,omitempty"`
	NowPlaying             *NowPlaying       `xml:"nowPlaying,omitempty" json:"nowPlaying,omitempty"`
	PlayQueue              *PlayQueue        `xml:"playQueue,omitempty" json:"playQueue,omitempty"`
	OpenSubsonicExtensions *[]Extension      `xml:"openSubsonicExtensions,omitempty" json:"openSubsonicExtensions,omitempty"`
	Empty                  *EmptyCollections `xml:"-" json:"-"`
	InternetRadioStations  *RadioStations    `xml:"internetRadioStations,omitempty" json:"internetRadioStations,omitempty"`
	Podcasts               *Podcasts         `xml:"podcasts,omitempty" json:"podcasts,omitempty"`
	NewestPodcasts         *NewestPodcasts   `xml:"newestPodcasts,omitempty" json:"newestPodcasts,omitempty"`
	SmartPlaylists         *SmartPlaylists   `xml:"smartPlaylists,omitempty" json:"smartPlaylists,omitempty"`
	PlayStats              *PlayStats        `xml:"playStats,omitempty" json:"playStats,omitempty"`
	PlayHistory            *PlayHistory      `xml:"playHistory,omitempty" json:"playHistory,omitempty"`
	Bookmarks              *Empty            `xml:"bookmarks,omitempty" json:"bookmarks,omitempty"`
	Videos                 *Videos           `xml:"videos,omitempty" json:"videos,omitempty"`
}

type EmptyCollections struct{}

// Videos 是 MV 列表（Subsonic 的 getVideos；id 形如 vi-<fid>，stream / getCoverArt 都认）
type Videos struct {
	Video []Child `xml:"video" json:"video"`
}
type Empty struct{}

type Error struct {
	Code    int    `xml:"code,attr" json:"code"`
	Message string `xml:"message,attr" json:"message"`
}

type License struct {
	Valid bool `xml:"valid,attr" json:"valid"`
}

type MusicFolder struct {
	ID   int    `xml:"id,attr" json:"id"`
	Name string `xml:"name,attr" json:"name"`
}

type MusicFolders struct {
	Folders []MusicFolder `xml:"musicFolder" json:"musicFolder"`
}

type ArtistRef struct {
	ID             string `xml:"id,attr" json:"id"`
	Name           string `xml:"name,attr" json:"name"`
	CoverArt       string `xml:"coverArt,attr,omitempty" json:"coverArt,omitempty"`
	ArtistImageURL string `xml:"artistImageUrl,attr,omitempty" json:"artistImageUrl,omitempty"`
	AlbumCount     int    `xml:"albumCount,attr" json:"albumCount"`
	Starred        string `xml:"starred,attr,omitempty" json:"starred,omitempty"`
	// Music 自己的扩展（其他客户端会忽略）：地区（华语/欧美/日本/韩国/其他）、
	// 类型（男/女/组合）、曲库里的歌曲数（网页“热门”就是按它排）
	Region    string `xml:"region,attr,omitempty" json:"region,omitempty"`
	Kind      string `xml:"kind,attr,omitempty" json:"kind,omitempty"`
	SongCount int    `xml:"songCount,attr,omitempty" json:"songCount,omitempty"`
}

type Index struct {
	Name    string      `xml:"name,attr" json:"name"`
	Artists []ArtistRef `xml:"artist" json:"artist"`
}

type Indexes struct {
	LastModified    int64   `xml:"lastModified,attr" json:"lastModified"`
	IgnoredArticles string  `xml:"ignoredArticles,attr" json:"ignoredArticles"`
	Index           []Index `xml:"index" json:"index"`
}

type Artists struct {
	IgnoredArticles string  `xml:"ignoredArticles,attr" json:"ignoredArticles"`
	Index           []Index `xml:"index" json:"index"`
}

type AlbumID3 struct {
	ID         string `xml:"id,attr" json:"id"`
	Name       string `xml:"name,attr" json:"name"`
	Title      string `xml:"title,attr,omitempty" json:"title,omitempty"`
	Artist     string `xml:"artist,attr,omitempty" json:"artist,omitempty"`
	ArtistID   string `xml:"artistId,attr,omitempty" json:"artistId,omitempty"`
	CoverArt   string `xml:"coverArt,attr,omitempty" json:"coverArt,omitempty"`
	SongCount  int    `xml:"songCount,attr" json:"songCount"`
	Duration   int    `xml:"duration,attr" json:"duration"`
	Created    string `xml:"created,attr" json:"created"`
	Year       int    `xml:"year,attr,omitempty" json:"year,omitempty"`
	Starred    string `xml:"starred,attr,omitempty" json:"starred,omitempty"`
	PlayCount  int    `xml:"playCount,attr,omitempty" json:"playCount,omitempty"`
	IsDir      bool   `xml:"isDir,attr,omitempty" json:"isDir,omitempty"`
	Parent     string `xml:"parent,attr,omitempty" json:"parent,omitempty"`
	Version    string `xml:"version,attr,omitempty" json:"version,omitempty"`
	UserRating int    `xml:"userRating,attr,omitempty" json:"userRating,omitempty"`
}

type ArtistFull struct {
	ArtistRef
	Albums []AlbumID3 `xml:"album" json:"album"`
}

type AlbumFull struct {
	AlbumID3
	Songs []Child `xml:"song" json:"song"`
}

type Child struct {
	ID          string      `xml:"id,attr" json:"id"`
	Parent      string      `xml:"parent,attr,omitempty" json:"parent,omitempty"`
	IsDir       bool        `xml:"isDir,attr" json:"isDir"`
	Title       string      `xml:"title,attr" json:"title"`
	Name        string      `xml:"name,attr,omitempty" json:"name,omitempty"`
	Album       string      `xml:"album,attr,omitempty" json:"album,omitempty"`
	Artist      string      `xml:"artist,attr,omitempty" json:"artist,omitempty"`
	Track       int         `xml:"track,attr,omitempty" json:"track,omitempty"`
	Year        int         `xml:"year,attr,omitempty" json:"year,omitempty"`
	CoverArt    string      `xml:"coverArt,attr,omitempty" json:"coverArt,omitempty"`
	Size        int64       `xml:"size,attr,omitempty" json:"size,omitempty"`
	ContentType string      `xml:"contentType,attr,omitempty" json:"contentType,omitempty"`
	Suffix      string      `xml:"suffix,attr,omitempty" json:"suffix,omitempty"`
	Duration    int         `xml:"duration,attr,omitempty" json:"duration,omitempty"`
	BitRate     int         `xml:"bitRate,attr,omitempty" json:"bitRate,omitempty"`
	Path        string      `xml:"path,attr,omitempty" json:"path,omitempty"`
	DiscNumber  int         `xml:"discNumber,attr,omitempty" json:"discNumber,omitempty"`
	Created     string      `xml:"created,attr,omitempty" json:"created,omitempty"`
	AlbumID     string      `xml:"albumId,attr,omitempty" json:"albumId,omitempty"`
	ArtistID    string      `xml:"artistId,attr,omitempty" json:"artistId,omitempty"`
	Type        string      `xml:"type,attr,omitempty" json:"type,omitempty"`
	MediaType   string      `xml:"mediaType,attr,omitempty" json:"mediaType,omitempty"`
	Starred     string      `xml:"starred,attr,omitempty" json:"starred,omitempty"`
	SampleRate  int         `xml:"samplingRate,attr,omitempty" json:"samplingRate,omitempty"`
	BitDepth    int         `xml:"bitDepth,attr,omitempty" json:"bitDepth,omitempty"`
	PlayCount   int         `xml:"playCount,attr,omitempty" json:"playCount,omitempty"`
	IsVideo     bool        `xml:"isVideo,attr,omitempty" json:"isVideo,omitempty"`
	UserRating  int         `xml:"userRating,attr,omitempty" json:"userRating,omitempty"`
	Played      string      `xml:"played,attr,omitempty" json:"played,omitempty"`
	ReplayGain  *ReplayGain `xml:"replayGain,omitempty" json:"replayGain,omitempty"`
	BPM         int         `xml:"bpm,attr,omitempty" json:"bpm,omitempty"`
	// getDailySongs: why this song ("常听 张学友", "好久没听")
	Why string `xml:"why,attr,omitempty" json:"why,omitempty"`
}

// ReplayGain is the OpenSubsonic extension; only track values are measured.
type ReplayGain struct {
	TrackGain float64 `xml:"trackGain,attr" json:"trackGain"`
	TrackPeak float64 `xml:"trackPeak,attr,omitempty" json:"trackPeak,omitempty"`
}

type Directory struct {
	ID       string  `xml:"id,attr" json:"id"`
	Parent   string  `xml:"parent,attr,omitempty" json:"parent,omitempty"`
	Name     string  `xml:"name,attr" json:"name"`
	Starred  string  `xml:"starred,attr,omitempty" json:"starred,omitempty"`
	Children []Child `xml:"child" json:"child"`
}

type AlbumList struct {
	Albums []AlbumID3 `xml:"album" json:"album"`
}

type DirList struct {
	Albums []Child `xml:"album" json:"album"`
}

type Songs struct {
	Songs []Child `xml:"song" json:"song"`
}

type SearchResult3 struct {
	Artists []ArtistRef `xml:"artist" json:"artist"`
	Albums  []AlbumID3  `xml:"album" json:"album"`
	Songs   []Child     `xml:"song" json:"song"`
}

type SearchResult2 struct {
	Artists []ArtistRef `xml:"artist" json:"artist"`
	Albums  []Child     `xml:"album" json:"album"`
	Songs   []Child     `xml:"song" json:"song"`
}

type Starred2 = SearchResult3

type Starred = SearchResult2

type PlaylistRef struct {
	ID        string `xml:"id,attr" json:"id"`
	Name      string `xml:"name,attr" json:"name"`
	Comment   string `xml:"comment,attr,omitempty" json:"comment,omitempty"`
	Owner     string `xml:"owner,attr" json:"owner"`
	Public    bool   `xml:"public,attr" json:"public"`
	SongCount int    `xml:"songCount,attr" json:"songCount"`
	Duration  int    `xml:"duration,attr" json:"duration"`
	Created   string `xml:"created,attr" json:"created"`
	Changed   string `xml:"changed,attr" json:"changed"`
	CoverArt  string `xml:"coverArt,attr,omitempty" json:"coverArt,omitempty"`
}

type Playlists struct {
	Playlists []PlaylistRef `xml:"playlist" json:"playlist"`
}

type PlaylistFull struct {
	PlaylistRef
	Entries []Child `xml:"entry" json:"entry"`
}

type Lyrics struct {
	Artist string `xml:"artist,attr,omitempty" json:"artist,omitempty"`
	Title  string `xml:"title,attr,omitempty" json:"title,omitempty"`
	Value  string `xml:",chardata" json:"value"`
}

type LyricLine struct {
	Start *int64 `xml:"start,attr,omitempty" json:"start,omitempty"`
	Value string `xml:",chardata" json:"value"`
}

type StructuredLyrics struct {
	Lang          string      `xml:"lang,attr" json:"lang"`
	Synced        bool        `xml:"synced,attr" json:"synced"`
	DisplayArtist string      `xml:"displayArtist,attr,omitempty" json:"displayArtist,omitempty"`
	DisplayTitle  string      `xml:"displayTitle,attr,omitempty" json:"displayTitle,omitempty"`
	Offset        int64       `xml:"offset,attr" json:"offset"`
	Lines         []LyricLine `xml:"line" json:"line"`
}

type LyricsList struct {
	StructuredLyrics []StructuredLyrics `xml:"structuredLyrics" json:"structuredLyrics"`
}

type Genres struct {
	Genres []struct{} `xml:"genre" json:"genre"`
}

type User struct {
	Username          string `xml:"username,attr" json:"username"`
	AdminRole         bool   `xml:"adminRole,attr" json:"adminRole"`
	StreamRole        bool   `xml:"streamRole,attr" json:"streamRole"`
	DownloadRole      bool   `xml:"downloadRole,attr" json:"downloadRole"`
	PlaylistRole      bool   `xml:"playlistRole,attr" json:"playlistRole"`
	CoverArtRole      bool   `xml:"coverArtRole,attr" json:"coverArtRole"`
	ScrobblingEnabled bool   `xml:"scrobblingEnabled,attr" json:"scrobblingEnabled"`
	Folders           []int  `xml:"folder" json:"folder"`
}

type ScanStatus struct {
	Scanning bool  `xml:"scanning,attr" json:"scanning"`
	Count    int64 `xml:"count,attr" json:"count"`
}

type NowPlaying struct {
	Entries []Child `xml:"entry" json:"entry"`
}

type PlayQueue struct {
	Current   string  `xml:"current,attr,omitempty" json:"current,omitempty"`
	Position  int64   `xml:"position,attr,omitempty" json:"position,omitempty"`
	Username  string  `xml:"username,attr" json:"username"`
	Changed   string  `xml:"changed,attr" json:"changed"`
	ChangedBy string  `xml:"changedBy,attr" json:"changedBy"`
	Entries   []Child `xml:"entry" json:"entry"`
}

type Extension struct {
	Name     string `xml:"name,attr" json:"name"`
	Versions []int  `xml:"versions" json:"versions"`
}

type ArtistInfo struct {
	Biography      string `xml:"biography,omitempty" json:"biography,omitempty"`
	SmallImageURL  string `xml:"smallImageUrl,omitempty" json:"smallImageUrl,omitempty"`
	MediumImageURL string `xml:"mediumImageUrl,omitempty" json:"mediumImageUrl,omitempty"`
	LargeImageURL  string `xml:"largeImageUrl,omitempty" json:"largeImageUrl,omitempty"`
}

type AlbumInfo struct {
	Notes         string `xml:"notes,omitempty" json:"notes,omitempty"`
	SmallImageURL string `xml:"smallImageUrl,omitempty" json:"smallImageUrl,omitempty"`
}

type RadioStation struct {
	ID          string `xml:"id,attr" json:"id"`
	Name        string `xml:"name,attr" json:"name"`
	StreamURL   string `xml:"streamUrl,attr" json:"streamUrl"`
	HomePageURL string `xml:"homePageUrl,attr,omitempty" json:"homePageUrl,omitempty"`
}

type RadioStations struct {
	Stations []RadioStation `xml:"internetRadioStation" json:"internetRadioStation"`
}

type PodcastEpisode struct {
	ID          string `xml:"id,attr" json:"id"`
	StreamID    string `xml:"streamId,attr,omitempty" json:"streamId,omitempty"`
	ChannelID   string `xml:"channelId,attr" json:"channelId"`
	Title       string `xml:"title,attr" json:"title"`
	Description string `xml:"description,attr,omitempty" json:"description,omitempty"`
	PublishDate string `xml:"publishDate,attr,omitempty" json:"publishDate,omitempty"`
	Status      string `xml:"status,attr" json:"status"`
	Duration    int    `xml:"duration,attr,omitempty" json:"duration,omitempty"`
	CoverArt    string `xml:"coverArt,attr,omitempty" json:"coverArt,omitempty"`
	Suffix      string `xml:"suffix,attr,omitempty" json:"suffix,omitempty"`
	ContentType string `xml:"contentType,attr,omitempty" json:"contentType,omitempty"`
	Size        int64  `xml:"size,attr,omitempty" json:"size,omitempty"`
	IsDir       bool   `xml:"isDir,attr" json:"isDir"`
	Artist      string `xml:"artist,attr,omitempty" json:"artist,omitempty"`
}

type PodcastChannel struct {
	ID               string           `xml:"id,attr" json:"id"`
	URL              string           `xml:"url,attr" json:"url"`
	Title            string           `xml:"title,attr,omitempty" json:"title,omitempty"`
	Description      string           `xml:"description,attr,omitempty" json:"description,omitempty"`
	CoverArt         string           `xml:"coverArt,attr,omitempty" json:"coverArt,omitempty"`
	OriginalImageURL string           `xml:"originalImageUrl,attr,omitempty" json:"originalImageUrl,omitempty"`
	Status           string           `xml:"status,attr" json:"status"`
	ErrorMessage     string           `xml:"errorMessage,attr,omitempty" json:"errorMessage,omitempty"`
	Episodes         []PodcastEpisode `xml:"episode" json:"episode,omitempty"`
}

type Podcasts struct {
	Channels []PodcastChannel `xml:"channel" json:"channel"`
}

type NewestPodcasts struct {
	Episodes []PodcastEpisode `xml:"episode" json:"episode"`
}

// SmartPlaylists 是 Music 的扩展：智能歌单规则（JSON 文本），账号里存一份，三端共用
type SmartPlaylists struct {
	Changed string `xml:"changed,attr,omitempty" json:"changed,omitempty"`
	Data    string `xml:",chardata" json:"data"`
}

type StatItem struct {
	ID       string `xml:"id,attr" json:"id"`
	Name     string `xml:"name,attr" json:"name"`
	Artist   string `xml:"artist,attr,omitempty" json:"artist,omitempty"`
	CoverArt string `xml:"coverArt,attr,omitempty" json:"coverArt,omitempty"`
	Count    int    `xml:"count,attr" json:"count"`
}

// PlayStats 是 Music 的扩展：服务器记下的听歌统计（网页、手机、Mac 的播放都算）
type PlayStats struct {
	Plays           int64      `xml:"plays,attr" json:"plays"`
	Minutes         int64      `xml:"minutes,attr" json:"minutes"`
	Songs           int64      `xml:"songs,attr" json:"songs"`
	Artists         int64      `xml:"artists,attr" json:"artists"`
	BusiestDay      string     `xml:"busiestDay,attr,omitempty" json:"busiestDay,omitempty"`
	BusiestDayPlays int        `xml:"busiestDayPlays,attr,omitempty" json:"busiestDayPlays,omitempty"`
	Hours           []int      `xml:"hour" json:"hour"`
	Months          []int      `xml:"month" json:"month"`
	TopSongs        []Child    `xml:"song" json:"song"`
	TopArtists      []StatItem `xml:"artist" json:"artist"`
	TopAlbums       []StatItem `xml:"album" json:"album"`
	FirstSong       *Child     `xml:"firstSong,omitempty" json:"firstSong,omitempty"`
}

type PlayHistory struct {
	Entries []Child `xml:"entry" json:"entry"`
}

// Mixes are the curated playlists (extension mixes).
type Mixes struct {
	Mixes []Mix `xml:"mix" json:"mix"`
}

type Mix struct {
	ID        string `xml:"id,attr" json:"id"`
	Name      string `xml:"name,attr" json:"name"`
	Category  string `xml:"category,attr" json:"category"`
	SongCount int    `xml:"songCount,attr" json:"songCount"`
	// played in running mode, time-stretched to the cadence
	Running bool `xml:"running,attr" json:"running"`
	// public NetEase playlists it was gathered from
	Playlists int    `xml:"playlists,attr" json:"playlists"`
	Updated   string `xml:"updated,attr,omitempty" json:"updated,omitempty"`
	CoverArt  string `xml:"coverArt,attr,omitempty" json:"coverArt,omitempty"`
}

type MixSources struct {
	Sources []MixSource `xml:"source" json:"source"`
}

type MixSource struct {
	ID    int64  `xml:"id,attr" json:"id"`
	Name  string `xml:"name,attr" json:"name"`
	Plays int64  `xml:"plays,attr" json:"plays"`
}
