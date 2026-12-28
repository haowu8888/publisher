package platforms

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"publisher/internal/activity"
	"publisher/internal/browser"
)

// Verify the platform-supplied route before uploading a file.
func verifyXhsActivity(ctx context.Context, b *browser.Browser, a activity.Campaign) error {
	target := a.VideoURL()
	if target == "" {
		return errors.New("缺少有效的小红书官方投稿入口")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	page, err := statsPage(ctx, b, target)
	if err != nil {
		return err
	}
	defer page.Close()
	const routeCheck = `async id=>{
   const until=Date.now()+8000;
   while(Date.now()<until){
     if (location.origin!=="https://creator.xiaohongshu.com" ||
         location.pathname!=="/publish/publish" ||
         new URLSearchParams(location.search).get("activity_id")!==id)
       return "平台未保留官方活动编号";
     const body=document.body?.innerText??"";
     const note=body.match(/活动(?:已结束|已下架|已失效)|投稿已截止|暂无参与资格|不符合参与条件/);
     if(note)return note[0];
     const picker=[...document.querySelectorAll("input[type=file]")].find(x=>/mp4|video/.test(x.accept));
     if(picker&&!picker.disabled)return "";
     await new Promise(r=>setTimeout(r,200));
   }
   return "活动投稿页没有提供视频上传入口";
 }`
	res, err := page.Eval(routeCheck, strings.TrimPrefix(a.ID, "xiaohongshu/"))
	if err != nil {
		return fmt.Errorf("核对小红书活动投稿入口：%w", err)
	}
	if reason := res.Value.Str(); reason != "" {
		return errors.New(reason)
	}
	return nil
}
