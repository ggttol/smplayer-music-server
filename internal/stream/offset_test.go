package stream

import "testing"

// 审计 M7：带起始时间的播放不能直通整个文件（直通会从 0:00 开始，界面却显示偏移）
func TestOffsetIsTranscoded(t *testing.T) {
	src := Source{Key: "k", Ext: "mp3"}
	if !choose(src, QHigh).direct {
		t.Fatal("whole mp3 should pass through")
	}
	src.StartMs = 30000
	if choose(src, QHigh).direct {
		t.Fatal("mp3 with offset passed through from 0:00")
	}
	src = Source{Key: "k", Ext: "flac", StartMs: 30000}
	if choose(src, QOrig).direct {
		t.Fatal("flac with offset passed through from 0:00")
	}
}
