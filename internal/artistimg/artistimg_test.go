package artistimg

import (
	"reflect"
	"testing"
)

func TestCandidates(t *testing.T) {
	cases := map[string][]string{
		"赵薇":            {"赵薇"},
		"周艳泓(周彦宏)":      {"周艳泓(周彦宏)", "周艳泓", "周彦宏"},
		"Teng Ger（腾格尔）": {"Teng Ger（腾格尔）", "Teng Ger", "腾格尔"},
	}
	for in, want := range cases {
		if got := candidates(in); !reflect.DeepEqual(got, want) {
			t.Errorf("candidates(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPlainTitle(t *testing.T) {
	for in, want := range map[string]string{
		"16 1983 淡淡幽情(宝丽金 2427377 - 宝丽金9829422)": "淡淡幽情",
		"CD～12 邓丽君 水上人":                          "邓丽君 水上人",
		"CD 16 你（あなた） - まごころ 1980":               "你 - まごころ",
		"爱相随 国语大碟1995 7":                         "爱相随",
		"祝福 - 宝丽金原版":                             "祝福",
		"燃烧爱情 快乐唱片原版":                            "燃烧爱情",
		"天下第一流 上华":                               "天下第一流",
		"复克 (CD + DVD) (首批德国压碟)2013 07 26":       "复克",
		"像我这样的朋友（国语）":                            "像我这样的朋友",
		"第5集 - 爱情更美丽":                            "爱情更美丽",
		"秋色 陈慧娴(25周年)(首批限量版)":                    "秋色 陈慧娴",
		"爱慕":   "",
		"1989": "",
	} {
		if got := plainTitle(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	keys := albumKeys("秋色 陈慧娴(25周年)(首批限量版)", "陈慧娴")
	if len(keys) < 2 || keys[0].query != "秋色" {
		t.Errorf("keys: %+v", keys)
	}
	if keys = albumKeys("像我这样的朋友（国语）", "谭咏麟"); keys[0].query != "像我这样的朋友" {
		t.Errorf("keys: %+v", keys)
	}
}
