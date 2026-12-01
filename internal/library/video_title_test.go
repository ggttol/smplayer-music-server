package library

import "testing"

func TestCleanVideoTitle(t *testing.T) {
	for _, c := range [][3]string{
		{"AVSQE08也要好也要爽", "张美玲", "也要好也要爽"},
		{"Stay Here(1)", "薛之谦", "Stay Here"},
		{"洋葱Onion]", "五月天", "洋葱Onion"},
		{"弱点 GANG.COM] 港网", "李千娜", "弱点"},
		{"不想你走(无损FLAC).622p", "王洋", "不想你走"},
		{"张美玲 - 伞下的世界", "张美玲", "伞下的世界"},
		{"请跟我走(VEVO)", "陈柏宇", "请跟我走"},
		{"1121", "陈伟霆", "1121"},
		{"周柏豪、连诗雅 - 日落日出", "周柏豪", "周柏豪、连诗雅 - 日落日出"},
	} {
		if got := cleanVideoTitle(c[0], c[1]); got != c[2] {
			t.Errorf("%q → %q, want %q", c[0], got, c[2])
		}
	}
}
