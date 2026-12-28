package platforms

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/input"
)

func bjhVideoTopics(ctx context.Context, page *rod.Page, editor *rod.Element, j Job, title string) (string, error) {
	room := bjhVideoLimits.Title - len([]rune(title))
	var skipped []string
	for _, tag := range j.Material.Tags {
		width := len([]rune(tag)) + 3
		if room < width {
			continue
		}
		selected, err := bjhTopic(ctx, page, editor, tag)
		if err != nil {
			return "", err
		}
		if selected {
			room -= width
			continue
		}
		skipped = append(skipped, tag)
	}
	if len(skipped) == 0 {
		return "", nil
	}
	return "（未找到话题，已跳过：" + strings.Join(skipped, "、") + "）", nil
}

func bjhTopic(ctx context.Context, page *rod.Page, editor *rod.Element, tag string) (bool, error) {
	before, err := editor.Eval(`()=>this.textContent`)
	if err != nil {
		return false, err
	}
	typed := " #" + tag
	if err := typeInto(page, editor, typed); err != nil {
		return false, err
	}
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		if err := sleep(ctx, 500*time.Millisecond); err != nil {
			return false, err
		}
		selected, err := page.Timeout(evalTimeout).Eval(bjhSelectTopicJS, tag)
		if err != nil {
			return false, err
		}
		if selected.Value.Bool() {
			return true, sleep(ctx, 500*time.Millisecond)
		}
	}
	return false, removeBjhUnmatched(page, editor, before.Value.Str(), typed)
}

const bjhSelectTopicJS = `tag=>{
 const normalized=x=>x.replace(/[#\s\u200b]/g,"").toLowerCase();
 const items=[...document.querySelectorAll('[class*="topicItem"]')].filter(e=>e.getClientRects().length);
 const match=items.find(e=>normalized(e.querySelector('[class*="topicName"]')?.textContent??"")===normalized(tag));
 if(!match)return false;
 match.click();
 return true;
}`

func removeBjhUnmatched(page *rod.Page, editor *rod.Element, before, typed string) error {
	found, err := editor.Eval(selectPendingBjhTopic, before, typed)
	if err != nil {
		return err
	}
	if !found.Value.Bool() {
		return errors.New("百家号未匹配话题的位置已变化，已暂停提交供检查")
	}
	if err := page.Keyboard.Type(input.Backspace); err != nil {
		return err
	}
	remaining, err := editor.Eval(`()=>this.textContent`)
	if err != nil {
		return err
	}
	if normalizeBjhText(remaining.Value.Str()) != normalizeBjhText(before) {
		return errors.New("百家号未清掉残留话题，已暂停提交供检查")
	}
	return nil
}

func normalizeBjhText(text string) string {
	text = strings.ReplaceAll(text, "\u200b", "")
	return strings.ReplaceAll(text, "\u00a0", " ")
}

// Selection and Backspace notify the rich-text editor through its normal input path.
const selectPendingBjhTopic = `function(before,typed){
 const normalized=value=>value.replace(/\u200b/g,"").replace(/\u00a0/g," ");
 const wantBefore=normalized(before);
 const wantTyped=normalized(typed);
 if(normalized(this.textContent)!==wantBefore+wantTyped)return false;
 this.focus();
 const walker=document.createTreeWalker(this,NodeFilter.SHOW_TEXT);
 let count=0,start=null,end=null,offset=0;
 for(let node=walker.nextNode();node;node=walker.nextNode()){
  end=node;
  const raw=node.nodeValue||"";
  for(let i=0;i<raw.length;i++){
   if(raw[i]==="\u200b")continue;
   if(!start&&count===wantBefore.length){start=node;offset=i}
   count++;
  }
 }
 if(!start||!end)return false;
 const range=document.createRange();
 range.setStart(start,offset);
 range.setEnd(end,end.length);
 const selection=getSelection();
 selection.removeAllRanges();
 selection.addRange(range);
 return true;
}`

const bjhUnmatchedDialog = `()=>{
 const visible=el=>el.getClientRects().length&&getComputedStyle(el).visibility!=="hidden";
 const buttons=[...document.querySelectorAll("button")].filter(b=>visible(b)&&!b.disabled&&b.innerText.trim()==="不处理");
 for(const b of buttons){
  for(let el=b.parentElement;el&&el!==document.body;el=el.parentElement){
   const text=el.innerText.trim();
   if(text.length>300)break;
   if(!text.includes("作品描述中存在未匹配的话题/@内容")||!text.includes("自动匹配"))continue;
   return b;
  }
 }
 return null;
}`

func bjhTopicWarning(page *rod.Page, handled *bool) error {
	result, err := page.Timeout(evalTimeout).Eval(`(handled)=>{
  const button=(`+bjhUnmatchedDialog+`)();
  if(!button)return false;
  if(!handled)button.click();
  return true;
 }`, *handled)
	if err != nil {
		return err
	}
	if !result.Value.Bool() {
		return nil
	}
	*handled = true
	return nil
}
