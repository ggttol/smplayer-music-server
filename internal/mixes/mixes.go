// Package mixes defines the curated playlists the server builds every week
// from public NetEase playlists (jobs.MixJob): by NetEase's own playlist
// category, by keyword, or both, matched to the library.
package mixes

// Mix is one curated playlist.
type Mix struct {
	ID       string
	Name     string
	Category string
	// NetEase playlist category (歌单广场 tag) whose hot playlists count
	Tag string
	// keywords whose playlist search results count
	Keywords []string
	// running lists play in running mode, time-stretched to the cadence
	Running bool
	// keep instrumental, accompaniment and karaoke versions (light music,
	// study, sleep); left out elsewhere
	Instrumental bool
}

// Categories in display order.
var Categories = []string{"运动", "场景", "心情", "风格", "语种", "年代"}

var All = []Mix{
	{ID: "run", Name: "跑步", Category: "运动", Keywords: []string{"跑步", "跑步 节奏", "running"}, Running: true},
	{ID: "run-cn", Name: "华语跑步", Category: "运动", Keywords: []string{"华语 跑步", "中文 跑步"}, Running: true},
	{ID: "run-en", Name: "欧美跑步", Category: "运动", Keywords: []string{"欧美 跑步", "running playlist"}, Running: true},
	{ID: "run-edm", Name: "电音跑步", Category: "运动", Keywords: []string{"电音 跑步", "EDM 跑步"}, Running: true},
	{ID: "jog", Name: "慢跑", Category: "运动", Keywords: []string{"慢跑", "轻松跑", "慢跑 160"}, Running: true},
	{ID: "sprint", Name: "快跑", Category: "运动", Keywords: []string{"快跑", "跑步 180bpm", "冲刺 跑步", "间歇跑"}, Running: true},
	{ID: "burn", Name: "健身燃脂", Category: "运动", Tag: "运动", Keywords: []string{"健身", "燃脂", "HIIT"}},
	{ID: "cycle", Name: "骑行", Category: "运动", Keywords: []string{"骑行", "动感单车"}},
	{ID: "yoga", Name: "瑜伽拉伸", Category: "运动", Keywords: []string{"瑜伽", "拉伸 放松"}, Instrumental: true},

	{ID: "morning", Name: "清晨", Category: "场景", Tag: "清晨", Keywords: []string{"清晨", "早安 歌单"}},
	{ID: "night", Name: "夜晚", Category: "场景", Tag: "夜晚", Keywords: []string{"深夜", "夜晚 歌单"}},
	{ID: "study", Name: "学习专注", Category: "场景", Tag: "学习", Keywords: []string{"学习 专注", "写作业"}, Instrumental: true},
	{ID: "work", Name: "工作", Category: "场景", Tag: "工作", Keywords: []string{"工作 歌单", "上班"}},
	{ID: "commute", Name: "通勤路上", Category: "场景", Tag: "地铁", Keywords: []string{"通勤"}},
	{ID: "drive", Name: "开车", Category: "场景", Tag: "驾车"},
	{ID: "travel", Name: "旅行", Category: "场景", Tag: "旅行"},
	{ID: "tea", Name: "下午茶", Category: "场景", Tag: "下午茶"},
	{ID: "sleep", Name: "睡前", Category: "场景", Keywords: []string{"睡前", "助眠"}, Instrumental: true},
	{ID: "walk", Name: "散步", Category: "场景", Tag: "散步"},

	{ID: "healing", Name: "治愈", Category: "心情", Tag: "治愈"},
	{ID: "sad", Name: "伤感", Category: "心情", Tag: "伤感"},
	{ID: "happy", Name: "快乐", Category: "心情", Tag: "快乐"},
	{ID: "romantic", Name: "浪漫", Category: "心情", Tag: "浪漫"},
	{ID: "relax", Name: "放松", Category: "心情", Tag: "放松", Keywords: []string{"放松", "减压"}},
	{ID: "nostalgia", Name: "怀旧", Category: "心情", Tag: "怀旧"},
	{ID: "quiet", Name: "安静", Category: "心情", Tag: "安静", Keywords: []string{"安静 歌单", "一个人 安静"}},
	{ID: "lonely", Name: "孤独", Category: "心情", Tag: "孤独"},

	{ID: "pop", Name: "流行", Category: "风格", Tag: "流行"},
	{ID: "rock", Name: "摇滚", Category: "风格", Tag: "摇滚", Keywords: []string{"摇滚 经典", "华语摇滚"}},
	{ID: "folk", Name: "民谣", Category: "风格", Tag: "民谣"},
	{ID: "electronic", Name: "电子", Category: "风格", Tag: "电子", Keywords: []string{"电音", "EDM"}},
	{ID: "rap", Name: "说唱", Category: "风格", Tag: "说唱", Keywords: []string{"中文说唱", "hip hop"}},
	{ID: "light", Name: "轻音乐", Category: "风格", Tag: "轻音乐", Keywords: []string{"轻音乐", "纯音乐 钢琴"}, Instrumental: true},
	{ID: "jazz", Name: "爵士", Category: "风格", Tag: "爵士", Keywords: []string{"爵士", "jazz"}},
	{ID: "rnb", Name: "R&B", Category: "风格", Tag: "R&B/Soul"},
	{ID: "guofeng", Name: "古风", Category: "风格", Tag: "古风"},
	{ID: "classical", Name: "古典", Category: "风格", Tag: "古典", Keywords: []string{"古典音乐", "古典 名曲"}, Instrumental: true},

	{ID: "mandarin", Name: "华语", Category: "语种", Tag: "华语"},
	{ID: "western", Name: "欧美", Category: "语种", Tag: "欧美"},
	{ID: "japanese", Name: "日语", Category: "语种", Tag: "日语"},
	{ID: "korean", Name: "韩语", Category: "语种", Tag: "韩语"},
	{ID: "cantonese", Name: "粤语", Category: "语种", Tag: "粤语"},

	{ID: "70s", Name: "70后", Category: "年代", Tag: "70后"},
	{ID: "80s", Name: "80后", Category: "年代", Tag: "80后"},
	{ID: "90s", Name: "90后", Category: "年代", Tag: "90后"},
	{ID: "00s", Name: "00后", Category: "年代", Tag: "00后"},
	{ID: "ktv", Name: "KTV 必点", Category: "年代", Tag: "KTV"},
	{ID: "classic", Name: "经典", Category: "年代", Tag: "经典"},
}

// Find returns the mix with id, or nil.
func Find(id string) *Mix {
	for i := range All {
		if All[i].ID == id {
			return &All[i]
		}
	}
	return nil
}
