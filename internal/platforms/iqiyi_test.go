package platforms

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestIqiyiStripSensitive(t *testing.T) {
	ctx := context.Background()

	t.Run("single phrase", func(t *testing.T) {
		in := "面向游戏开发、虚拟现实和机器人仿真训练。"
		cleaned, removed, ok := iqiyiStripSensitive(ctx, in, func(s string) (bool, error) {
			return strings.Contains(s, "机器人仿真"), nil
		})
		if !ok {
			t.Fatal("want ok=true")
		}
		if want := "面向游戏开发、虚拟现实和训练。"; cleaned != want {
			t.Errorf("cleaned = %q, want %q", cleaned, want)
		}
		if !slices.Equal(removed, []string{"机器人仿真"}) {
			t.Errorf("removed = %q, want [机器人仿真]", removed)
		}
	})

	t.Run("multiple and repeated phrases", func(t *testing.T) {
		in := "前面有违禁词A，中间是违禁词B，后面再提一次违禁词A。"
		cleaned, removed, ok := iqiyiStripSensitive(ctx, in, func(s string) (bool, error) {
			return strings.Contains(s, "违禁词A") || strings.Contains(s, "违禁词B"), nil
		})
		if !ok {
			t.Fatal("want ok=true")
		}
		if want := "前面有，中间是，后面再提一次。"; cleaned != want {
			t.Errorf("cleaned = %q, want %q", cleaned, want)
		}
		if !slices.Equal(removed, []string{"违禁词A", "违禁词B"}) {
			t.Errorf("removed = %q, want [违禁词A 违禁词B]", removed)
		}
	})

	t.Run("clean text unchanged", func(t *testing.T) {
		in := "正常的视频简介"
		cleaned, removed, ok := iqiyiStripSensitive(ctx, in, func(string) (bool, error) {
			return false, nil
		})
		if !ok || cleaned != in || len(removed) != 0 {
			t.Errorf("got (%q, %q, %v), want (%q, nil, true)", cleaned, removed, ok, in)
		}
	})

	t.Run("whole text rejected falls back", func(t *testing.T) {
		in := "这是一段整体被模型判为不适宜展现但没有单个短敏感词的超长简介文本内容。"
		_, _, ok := iqiyiStripSensitive(ctx, in, func(s string) (bool, error) {
			return len([]rune(s)) > 25, nil
		})
		if ok {
			t.Error("want ok=false when minimal bad span exceeds maxWordLen")
		}
	})

	t.Run("api error falls back", func(t *testing.T) {
		_, _, ok := iqiyiStripSensitive(ctx, "有问题的简介", func(string) (bool, error) {
			return false, errors.New("network error")
		})
		if ok {
			t.Error("want ok=false on checker error")
		}
	})

	t.Run("more than 5 distinct words falls back", func(t *testing.T) {
		words := []string{"词1", "词2", "词3", "词4", "词5", "词6"}
		in := "开始" + strings.Join(words, "、") + "结束"
		_, _, ok := iqiyiStripSensitive(ctx, in, func(s string) (bool, error) {
			for _, w := range words {
				if strings.Contains(s, w) {
					return true, nil
				}
			}
			return false, nil
		})
		if ok {
			t.Error("want ok=false when more than 5 distinct sensitive words")
		}
	})
}

func TestIqiyiHasDescSensitive(t *testing.T) {
	if !iqiyiHasDescSensitive([]string{"简介含有敏感内容, 请修改"}) {
		t.Error("should match 简介含有敏感内容")
	}
	if !iqiyiHasDescSensitive([]string{"简介含有不适宜展现内容，建议修改"}) {
		t.Error("should match 简介含有不适宜展现内容")
	}
	if iqiyiHasDescSensitive([]string{"标题含有敏感内容, 请修改"}) {
		t.Error("should not match title error")
	}
}
