package main

// ui_warnings_test.go — every warning and refusal the page shows has one shape: what
// happened, why it matters, what to do, each short, with the technical detail folded in a
// Details block. And every radio button sits on the left of its label, on the same line.
//
// The first test reads the page for the old ways of saying a warning and runs the page's own
// warnHtml/shapeOf/toast/dlgErr under node (the harness in durable_completion_ui_test.go).
// The second reads the markup and the style rules.

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func uiSourceText(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("ui", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func lineOf(s string, at int) int { return 1 + strings.Count(s[:at], "\n") }

func TestUI_EveryWarningUsesTheSharedShape(t *testing.T) {
	src := uiSourceText(t)

	// 1. No warning toast is a bare sentence: it passes lines, an error, or a variable.
	bareToast := regexp.MustCompile(`toast\('(?:[^'\\]|\\.)*'(?:\s*\+[^,;(){}]*)?,\s*1\)`)
	for _, m := range bareToast.FindAllStringIndex(src, -1) {
		t.Errorf("ui/index.html:%d: a warning toast is one bare sentence; give it what, why and todo: %.120s", lineOf(src, m[0]), src[m[0]:m[1]])
	}
	// 2. No window error is a bare sentence either, and a box a window needs names its lines.
	if m := regexp.MustCompile(`dlgErr\('[^']`).FindStringIndex(src); m != nil {
		t.Errorf("ui/index.html:%d: dlgErr is given a bare sentence", lineOf(src, m[0]))
	}
	for _, m := range regexp.MustCompile(`\b(?:need|fail)\('[A-Za-z_0-9]*',\s*['"\x60]`).FindAllStringIndex(src, -1) {
		t.Errorf("ui/index.html:%d: need/fail is given a bare sentence: %.100s", lineOf(src, m[0]), src[m[0]:m[1]])
	}
	// 3. Red error text is never written by hand. The one status label left is a word in a list.
	for _, m := range regexp.MustCompile(`class="err"`).FindAllStringIndex(src, -1) {
		line := src[m[0]:]
		if i := strings.Index(line, "\n"); i >= 0 {
			line = line[:i]
		}
		if !strings.Contains(line, "not locatable in the catalog") {
			t.Errorf("ui/index.html:%d: a hand-made error block; use wbox/errBox: %.120s", lineOf(src, m[0]), line)
		}
	}
	// 4. Native confirm and prompt calls live in ask3 only, apart from four plain input prompts.
	for _, m := range regexp.MustCompile(`\b(?:confirm|prompt)\(`).FindAllStringIndex(src, -1) {
		line := src[strings.LastIndex(src[:m[0]], "\n")+1:]
		line = line[:strings.Index(line, "\n")]
		if strings.Contains(line, "const ask3=") || strings.Contains(line, "prompt('") {
			continue
		}
		t.Errorf("ui/index.html:%d: a confirm or prompt outside ask3: %.120s", lineOf(src, m[0]), line)
	}
	// 5. Every line written out in full is short, whole and ends like a sentence.
	lineRe := regexp.MustCompile(`\b(what|why|todo):'((?:[^'\\]|\\.)*)'\s*[,}]`)
	n := 0
	for _, m := range lineRe.FindAllStringSubmatchIndex(src, -1) {
		line := strings.ReplaceAll(src[m[4]:m[5]], `\'`, "'")
		n++
		if w := len(strings.Fields(line)); w == 0 || w > 15 {
			t.Errorf("ui/index.html:%d: a %s line of %d words (about 12 at most): %q", lineOf(src, m[0]), src[m[2]:m[3]], w, line)
		}
		if !strings.HasSuffix(line, ".") && !strings.HasSuffix(line, "?") {
			t.Errorf("ui/index.html:%d: a %s line does not end like a sentence: %q", lineOf(src, m[0]), src[m[2]:m[3]], line)
		}
	}
	if n < 150 {
		t.Errorf("only %d written-out warning lines found; did the shape change?", n)
	}

	// 6. The page's own code builds the shape.
	runUIHarness(t, "ui_warnings_harness.js", uiWarningsAssertions,
		"SKIPPED, NOT PASSED: node is not on PATH, so warnHtml, toast and dlgErr in ui/index.html were NOT executed here.")
}

const uiWarningsAssertions = `
const __fail=[];
const ck=(cond,msg)=>{if(!cond)__fail.push(msg)};
const parts=h=>({w1:(h.match(/<p class="w1">/g)||[]).length,w2:(h.match(/<p class="w2">/g)||[]).length,w3:(h.match(/<p class="w3">/g)||[]).length,
  det:(h.match(/<details class="wdet">/g)||[]).length,shape:/^<div class="wbox/.test(h)});
const words=s=>s.split(/\s+/).filter(Boolean).length;
const lines=h=>['w1','w2','w3'].map(k=>{const m=h.match(new RegExp('<p class="'+k+'">(.*?)(?: <a |</p>)'));return m?m[1]:''});
const threeLines=(h,what)=>{const p=parts(h);ck(p.shape&&p.w1===1&&p.w2===1&&p.w3===1,what+': not three lines: '+h);
  for(const l of lines(h))ck(l&&words(l)<=19,what+': a line is empty or long: "'+l+'"')};

// a message the code knows nothing more about is that one sentence, with no filler line
const oneLine=(h,what)=>{const p=parts(h);ck(p.shape&&p.w1===1&&p.w2===0&&p.w3===0&&p.det===0,what+': not one line alone: '+h)};
// whatever the input, a line that points to Details comes with a Details block
for(const m of ['archive not found','A. B.','The disk is full. Open Details to see.',{what:'A.',why:'B.',todo:'Open Details for the reason.'},{what:'A.',why:'B.',todo:'Open Details.',detail:'raw'}]){
  const x=warnHtml(m);ck(!(/Open Details|see Details/.test(x.replace(/<details[\s\S]*<\/details>/,''))&&parts(x).det===0),'a line points to Details that is not there: '+x)}
// an authored warning, with detail folded
let h=warnHtml({what:'The folder is full.',why:'Nothing more can be written.',todo:'Free some space.',detail:'C:/x: no space left on device (28)'});
threeLines(h,'authored');ck(parts(h).det===1&&h.includes('no space left'),'the detail is folded in Details: '+h);
h=warnHtml({what:'No folder is chosen.',why:'There is nowhere to write.',todo:'Choose one.'});
ck(parts(h).det===0,'no detail, no Details block: '+h);
// a raw server sentence, split only where it is clean
h=warnHtml('archive not found');oneLine(h,'one sentence');ck(lines(h)[0]==='Archive not found.','a one-sentence error leads with that sentence: '+lines(h)[0]);
h=warnHtml('The disk is read-only. Data cannot be saved there. Choose another folder.');threeLines(h,'three sentences');
ck(lines(h)[0]==='The disk is read-only.'&&lines(h)[1]==='Data cannot be saved there.'&&lines(h)[2]==='Choose another folder.','three sentences become what, why, todo: '+JSON.stringify(lines(h)));
h=warnHtml('Obelisk stopped while it was restoring. The catalog open now is the one from the backup. Next: restore the same backup again.');
ck(lines(h)[2]==='Restore the same backup again.','a Next: sentence is the third line: '+JSON.stringify(lines(h)));
const long='refusing to build without content verification on Windows: build verify is "none" for this archive, and Windows builds temporarily require "contents" or "full". Set build verify to Contents or Full and build again.';
h=warnHtml(long);threeLines(h,'a long refusal');ck(h.includes(long.slice(0,60))&&parts(h).det===1,'the long text is kept whole in Details: '+h);
h=warnHtml('<b>x</b> & "y"');ck(!h.includes('<b>x</b>'),'text is escaped: '+h);
// an Error: its own lines, the server's lines, or its text
const e1=new Error('Choose a folder.');e1.shape={what:'No folder is chosen.',why:'There is nowhere to write.',todo:'Choose one.'};
threeLines(warnHtml(e1),'error with shape');
const e2=new Error('x');e2.body={what:'A.',why:'B.',todo:'C.',detail:'raw text',error:'x'};
h=warnHtml(e2);threeLines(h,'error with server lines');ck(h.includes('raw text')&&lines(h).join('|')==='A.|B.|C.','the server lines are used: '+h);
oneLine(warnHtml(new Error('disk is unreadable')),'plain error');
// the toast and the window use it
__toasts.length=0;toast('Saved');ck(__toasts[0].text==='Saved'&&!__toasts[0].bad,'a plain toast stays plain');
toast(new Error('disk is unreadable'),1);oneLine(__toasts[1].html,'warning toast');ck(__toasts[1].bad,'a warning toast is marked');
toast('Started — see Jobs','long');ck(!__toasts[2].bad&&__toasts[2].text.startsWith('Started'),'a long notice is not a warning');
dlgErr({what:'No folder is chosen.',why:'There is nowhere to write.',todo:'Choose one.'});threeLines(__el('#dlgerr').innerHTML,'window error');
dlgErr('');ck(__el('#dlgerr').innerHTML==='','an empty message clears the window error');
// confirms keep the three lines
let asked='';globalThis.confirm=m=>{asked=m;return true};ask3({what:'A.',why:'B.',todo:'C.',detail:'D.'});
ck(asked==='A.\nB.\nC.\n\nD.','a confirm keeps the three lines and sets detail below: '+JSON.stringify(asked));
// the unreachable-server and refusal errors carry their lines
globalThis.__fetch=async()=>{throw new TypeError('Failed to fetch')};
let caught=null;(async()=>{try{await api('GET','/api/x')}catch(e){caught=e}
  ck(caught&&caught.shape&&caught.shape.what&&caught.shape.why&&caught.shape.todo,'an unreachable server has the three lines');
  console.log(__fail.length?('FAIL\n'+__fail.join('\n')):'PASS');process.exit(__fail.length?1:0)})();
`

func TestUI_RadioButtonsSitBesideTheirLabels(t *testing.T) {
	src := uiSourceText(t)
	radios := regexp.MustCompile(`<input[^>]*type="radio"[^>]*>`).FindAllStringIndex(src, -1)
	if len(radios) < 8 {
		t.Fatalf("expected the page's radio buttons, found %d", len(radios))
	}
	for _, m := range radios {
		before := src[:m[0]]
		open := strings.LastIndex(before, "<label")
		if open < 0 || strings.LastIndex(before, "</label>") > open {
			t.Errorf("ui/index.html:%d: a radio button is not inside a label, so its text is not clickable", lineOf(src, m[0]))
			continue
		}
		tag := before[open:]
		if i := strings.Index(tag, ">"); i < 0 || strings.TrimSpace(tag[i+1:]) != "" {
			t.Errorf("ui/index.html:%d: something sits before the radio button in its label, so it is not on the left: %.80s", lineOf(src, m[0]), tag)
		}
		head := tag[:strings.Index(tag, ">")]
		if !strings.Contains(head, `class="row`) {
			t.Errorf("ui/index.html:%d: the label of a radio button is not a row (button and text on one line): %s", lineOf(src, m[0]), head)
		}
		rest := src[m[1]:]
		end := strings.Index(rest, "</label>")
		if end < 0 || strings.TrimSpace(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(rest[:end], "")) == "" {
			t.Errorf("ui/index.html:%d: a radio button has no text in its label", lineOf(src, m[0]))
		}
	}
	for _, rule := range []string{
		"input[type=radio],input[type=checkbox]{width:auto;padding:0;margin:3px 0 0;flex:none}",
		"label.row{flex-wrap:nowrap}",
		"label:has(>input[type=radio]){display:flex;flex-wrap:nowrap;",
	} {
		if !strings.Contains(src, rule) {
			t.Errorf("the style rule that keeps a radio button beside its text is missing: %s", rule)
		}
	}
}
