//go:build darwin || windows || linux

package main

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

var (
	reCNFullDate  = regexp.MustCompile(`(\d{4})\s*年\s*(\d{1,2})\s*月\s*(\d{1,2})\s*[日号]?`)
	reCNMonthDay  = regexp.MustCompile(`(\d{1,2})\s*月\s*(\d{1,2})\s*[日号]?`)
	reISODate     = regexp.MustCompile(`\b(\d{4})[-/](\d{1,2})[-/](\d{1,2})\b`)
	reSlashDate   = regexp.MustCompile(`\b(\d{1,2})/(\d{1,2})(?:/(\d{2,4}))?\b`)
	reEnglishMD   = regexp.MustCompile(`(?i)\b(jan(?:uary)?|feb(?:ruary)?|mar(?:ch)?|apr(?:il)?|may|jun(?:e)?|jul(?:y)?|aug(?:ust)?|sep(?:t(?:ember)?)?|oct(?:ober)?|nov(?:ember)?|dec(?:ember)?)\s+(\d{1,2})(?:st|nd|rd|th)?(?:,?\s+(\d{4}))?\b`)
	reEnglishDM   = regexp.MustCompile(`(?i)\b(\d{1,2})(?:st|nd|rd|th)?\s+(jan(?:uary)?|feb(?:ruary)?|mar(?:ch)?|apr(?:il)?|may|jun(?:e)?|jul(?:y)?|aug(?:ust)?|sep(?:t(?:ember)?)?|oct(?:ober)?|nov(?:ember)?|dec(?:ember)?)(?:,?\s+(\d{4}))?\b`)
	reCNRelative  = regexp.MustCompile(`(大后天|后天|今天|今日|明天|明日|昨天|昨日)`)
	reENRelative  = regexp.MustCompile(`(?i)\b(day after tomorrow|today|tomorrow|yesterday)\b`)
	reCNWeekday   = regexp.MustCompile(`(上|下|本|这)?\s*(?:周|星期|礼拜)\s*([一二三四五六日天])`)
	reENWeekday   = regexp.MustCompile(`(?i)\b(?:(next|this)\s+)?(monday|tuesday|wednesday|thursday|friday|saturday|sunday)\b`)
	reCNClock     = regexp.MustCompile(`(上午|早上|早晨|凌晨|中午|下午|傍晚|晚上|夜里|夜间|晚间)?\s*(\d{1,2}|[零〇一二两三四五六七八九十]{1,3})\s*[点时](?:(半)|(一刻)|(三刻)|(\d{1,2}|[零〇一二两三四五六七八九十]{1,3})\s*分?)?`)
	reColonTime   = regexp.MustCompile(`(上午|早上|早晨|凌晨|中午|下午|傍晚|晚上|夜里|夜间|晚间)?\s*(\d{1,2})[:：](\d{2})(?:\s*(am|pm|a\.m\.|p\.m\.))?`)
	reAMPM        = regexp.MustCompile(`(?i)\b(\d{1,2})(?::(\d{2}))?\s*(am|pm|a\.m\.|p\.m\.)`)
	englishMonths = []string{"january", "february", "march", "april", "may", "june", "july", "august", "september", "october", "november", "december"}
	englishDays   = []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"}
)

// parseTitleDue reads a due date and optional time from a todo title. A
// date without a time is due at the end of that day (23:59:59); a time
// without a date uses today, or tomorrow when that time has already passed.
func parseTitleDue(title string, now time.Time) (time.Time, bool) {
	text := strings.ToLower(strings.TrimSpace(title))
	if text == "" {
		return time.Time{}, false
	}
	now = now.Local()
	day, hasDate := titleDate(text, now)
	hour, minute, hasTime := titleTime(text, hasDate)
	if !hasDate && !hasTime {
		return time.Time{}, false
	}
	loc := now.Location()
	if !hasDate {
		d := time.Date(now.Year(), now.Month(), now.Day(), hour, minute, 0, 0, loc)
		if !d.After(now) {
			d = d.AddDate(0, 0, 1)
		}
		return d, true
	}
	if hasTime {
		return time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, loc), true
	}
	return time.Date(day.Year(), day.Month(), day.Day(), 23, 59, 59, 0, loc), true
}

// titleDate finds the date a title names, at local midnight.
func titleDate(text string, now time.Time) (time.Time, bool) {
	t, _, _, ok := titleDateMatch(text, now)
	return t, ok
}

// titleDateMatch finds the date a title names and the byte span of the
// matched text.
func titleDateMatch(text string, now time.Time) (time.Time, int, int, bool) {
	loc := now.Location()
	if m := reCNFullDate.FindStringSubmatchIndex(text); m != nil {
		y, _ := strconv.Atoi(submatch(text, m, 1))
		mo, _ := strconv.Atoi(submatch(text, m, 2))
		d, _ := strconv.Atoi(submatch(text, m, 3))
		if t, ok := makeDate(y, mo, d, loc); ok {
			return t, m[0], m[1], true
		}
	}
	if m := reISODate.FindStringSubmatchIndex(text); m != nil {
		y, _ := strconv.Atoi(submatch(text, m, 1))
		mo, _ := strconv.Atoi(submatch(text, m, 2))
		d, _ := strconv.Atoi(submatch(text, m, 3))
		if t, ok := makeDate(y, mo, d, loc); ok {
			return t, m[0], m[1], true
		}
	}
	if m := reSlashDate.FindStringSubmatchIndex(text); m != nil {
		mo, _ := strconv.Atoi(submatch(text, m, 1))
		d, _ := strconv.Atoi(submatch(text, m, 2))
		if ys := submatch(text, m, 3); ys != "" {
			y, _ := strconv.Atoi(ys)
			if y < 100 {
				y += 2000
			}
			if t, ok := makeDate(y, mo, d, loc); ok {
				return t, m[0], m[1], true
			}
		} else if t, ok := resolveMonthDay(mo, d, now); ok {
			return t, m[0], m[1], true
		}
	}
	if m := reCNMonthDay.FindStringSubmatchIndex(text); m != nil {
		mo, _ := strconv.Atoi(submatch(text, m, 1))
		d, _ := strconv.Atoi(submatch(text, m, 2))
		if t, ok := resolveMonthDay(mo, d, now); ok {
			return t, m[0], m[1], true
		}
	}
	if m := reEnglishMD.FindStringSubmatchIndex(text); m != nil {
		mo := monthNumber(submatch(text, m, 1))
		d, _ := strconv.Atoi(submatch(text, m, 2))
		if ys := submatch(text, m, 3); ys != "" {
			y, _ := strconv.Atoi(ys)
			if t, ok := makeDate(y, mo, d, loc); ok {
				return t, m[0], m[1], true
			}
		} else if t, ok := resolveMonthDay(mo, d, now); ok {
			return t, m[0], m[1], true
		}
	}
	if m := reEnglishDM.FindStringSubmatchIndex(text); m != nil {
		d, _ := strconv.Atoi(submatch(text, m, 1))
		mo := monthNumber(submatch(text, m, 2))
		if ys := submatch(text, m, 3); ys != "" {
			y, _ := strconv.Atoi(ys)
			if t, ok := makeDate(y, mo, d, loc); ok {
				return t, m[0], m[1], true
			}
		} else if t, ok := resolveMonthDay(mo, d, now); ok {
			return t, m[0], m[1], true
		}
	}
	if m := reCNRelative.FindStringSubmatchIndex(text); m != nil {
		offset := map[string]int{"今天": 0, "今日": 0, "明天": 1, "明日": 1, "后天": 2, "大后天": 3, "昨天": -1, "昨日": -1}[submatch(text, m, 1)]
		return dayOnly(now.AddDate(0, 0, offset), loc), m[0], m[1], true
	}
	if m := reENRelative.FindStringSubmatchIndex(text); m != nil {
		offset := map[string]int{"today": 0, "tomorrow": 1, "day after tomorrow": 2, "yesterday": -1}[strings.ToLower(submatch(text, m, 1))]
		return dayOnly(now.AddDate(0, 0, offset), loc), m[0], m[1], true
	}
	if m := reCNWeekday.FindStringSubmatchIndex(text); m != nil {
		t, ok := weekdayDate(now, cnWeekday(submatch(text, m, 2)), submatch(text, m, 1))
		return t, m[0], m[1], ok
	}
	if m := reENWeekday.FindStringSubmatchIndex(text); m != nil {
		t, ok := weekdayDate(now, enWeekday(submatch(text, m, 2)), strings.ToLower(submatch(text, m, 1)))
		return t, m[0], m[1], ok
	}
	return time.Time{}, 0, 0, false
}

func submatch(text string, idx []int, group int) string {
	if 2*group+1 >= len(idx) || idx[2*group] < 0 {
		return ""
	}
	return text[idx[2*group]:idx[2*group+1]]
}

// titleTime finds the time of day a title names.
func titleTime(text string, hasDate bool) (int, int, bool) {
	h, m, _, _, ok := titleTimeMatch(text, hasDate)
	return h, m, ok
}

// titleTimeMatch finds the time of day a title names and the byte span of
// the matched text.
func titleTimeMatch(text string, hasDate bool) (int, int, int, int, bool) {
	if m := reCNClock.FindStringSubmatchIndex(text); m != nil {
		hour, okH := parseClockNumber(submatch(text, m, 2))
		if okH {
			minute, okM := 0, true
			switch {
			case submatch(text, m, 3) != "":
				minute = 30
			case submatch(text, m, 4) != "":
				minute = 15
			case submatch(text, m, 5) != "":
				minute = 45
			case submatch(text, m, 6) != "":
				minute, okM = parseClockNumber(submatch(text, m, 6))
			}
			if okM && minute >= 0 && minute <= 59 {
				// "一点建议" is not 1 o'clock; a Chinese numeral hour
				// needs a period, a minute or a date around it.
				digits := isDigits(submatch(text, m, 2))
				if digits || submatch(text, m, 1) != "" || submatch(text, m, 3) != "" || submatch(text, m, 4) != "" || submatch(text, m, 5) != "" || submatch(text, m, 6) != "" || hasDate {
					hour = applyPeriod(hour, submatch(text, m, 1))
					if hour >= 0 && hour <= 23 {
						return hour, minute, m[0], m[1], true
					}
				}
			}
		}
	}
	if m := reColonTime.FindStringSubmatchIndex(text); m != nil {
		hour, _ := strconv.Atoi(submatch(text, m, 2))
		minute, _ := strconv.Atoi(submatch(text, m, 3))
		hour = applyPeriod(hour, submatch(text, m, 1))
		hour = applyPeriod(hour, strings.ToLower(submatch(text, m, 4)))
		if hour >= 0 && hour <= 23 && minute >= 0 && minute <= 59 {
			return hour, minute, m[0], m[1], true
		}
	}
	if m := reAMPM.FindStringSubmatchIndex(text); m != nil {
		hour, _ := strconv.Atoi(submatch(text, m, 1))
		minute := 0
		if submatch(text, m, 2) != "" {
			minute, _ = strconv.Atoi(submatch(text, m, 2))
		}
		hour = applyPeriod(hour, strings.ToLower(submatch(text, m, 3)))
		if hour >= 0 && hour <= 23 && minute >= 0 && minute <= 59 {
			return hour, minute, m[0], m[1], true
		}
	}
	return 0, 0, 0, 0, false
}

// titleDueSpan finds the date or time expression in a title and returns its
// rune span, along with the due time it resolves to.
func titleDueSpan(title string, now time.Time) (start, end int, due time.Time, ok bool) {
	due, ok = parseTitleDue(title, now)
	if !ok {
		return 0, 0, time.Time{}, false
	}
	trimmed := strings.TrimSpace(title)
	leading := strings.Index(title, trimmed)
	if leading < 0 {
		leading = 0
	}
	base := utf8.RuneCountInString(title[:leading])
	_, ds, de, dateOK := titleDateMatch(trimmed, now)
	_, _, ts, te, timeOK := titleTimeMatch(trimmed, dateOK)
	if !dateOK && !timeOK {
		return 0, 0, time.Time{}, false
	}
	startByte, endByte := ds, de
	if !dateOK {
		startByte, endByte = ts, te
	} else if timeOK {
		if ts < startByte {
			startByte = ts
		}
		if te > endByte {
			endByte = te
		}
	}
	start = base + utf8.RuneCountInString(trimmed[:startByte])
	end = base + utf8.RuneCountInString(trimmed[:endByte])
	return start, end, due, true
}

func dayOnly(t time.Time, loc *time.Location) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
}

func makeDate(y, m, d int, loc *time.Location) (time.Time, bool) {
	if y < 1 || y > 9999 || m < 1 || m > 12 || d < 1 || d > 31 {
		return time.Time{}, false
	}
	t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, loc)
	if t.Year() != y || int(t.Month()) != m || t.Day() != d {
		return time.Time{}, false
	}
	return t, true
}

// resolveMonthDay picks the next occurrence of a month and day: this year
// if it is not past, otherwise the next year (and a leap year for Feb 29).
func resolveMonthDay(month, day int, now time.Time) (time.Time, bool) {
	if month < 1 || month > 12 || day < 1 || day > 31 {
		return time.Time{}, false
	}
	loc := now.Location()
	today := dayOnly(now, loc)
	for i := 0; i < 8; i++ {
		y := now.Year() + i
		t := time.Date(y, time.Month(month), day, 0, 0, 0, 0, loc)
		if t.Month() != time.Month(month) || t.Day() != day {
			continue
		}
		if t.Before(today) {
			continue
		}
		return t, true
	}
	return time.Time{}, false
}

func weekdayDate(now time.Time, target int, prefix string) (time.Time, bool) {
	if target < 0 || target > 6 {
		return time.Time{}, false
	}
	loc := now.Location()
	today := dayOnly(now, loc)
	cur := (int(now.Weekday()) + 6) % 7 // Monday = 0
	monday := today.AddDate(0, 0, -cur)
	switch prefix {
	case "上", "last":
		return monday.AddDate(0, 0, -7+target), true
	case "下", "next":
		return monday.AddDate(0, 0, 7+target), true
	case "本", "这", "this":
		return monday.AddDate(0, 0, target), true
	default:
		return today.AddDate(0, 0, (target-cur+7)%7), true
	}
}

func cnWeekday(s string) int {
	switch s {
	case "一":
		return 0
	case "二":
		return 1
	case "三":
		return 2
	case "四":
		return 3
	case "五":
		return 4
	case "六":
		return 5
	case "日", "天":
		return 6
	}
	return -1
}

func enWeekday(s string) int {
	s = strings.ToLower(s)
	for i, name := range englishDays {
		if s == name {
			return i
		}
	}
	return -1
}

func monthNumber(s string) int {
	s = strings.ToLower(s)
	for i, name := range englishMonths {
		if strings.HasPrefix(name, s) {
			return i + 1
		}
	}
	return 0
}

func parseClockNumber(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	if n, err := strconv.Atoi(s); err == nil {
		return n, true
	}
	digits := map[rune]int{'零': 0, '〇': 0, '一': 1, '二': 2, '两': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9}
	rs := []rune(s)
	switch {
	case len(rs) == 1 && rs[0] == '十':
		return 10, true
	case len(rs) == 1:
		d, ok := digits[rs[0]]
		return d, ok
	case rs[0] == '十' && len(rs) == 2:
		if d, ok := digits[rs[1]]; ok {
			return 10 + d, true
		}
	case len(rs) >= 2 && rs[1] == '十':
		tens, ok := digits[rs[0]]
		if !ok {
			return 0, false
		}
		if len(rs) == 2 {
			return tens * 10, true
		}
		if len(rs) == 3 {
			if ones, ok := digits[rs[2]]; ok {
				return tens*10 + ones, true
			}
		}
	}
	return 0, false
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func applyPeriod(hour int, period string) int {
	switch strings.ToLower(period) {
	case "下午", "傍晚", "晚上", "夜里", "夜间", "晚间", "pm", "p.m.":
		if hour < 12 {
			hour += 12
		}
	case "上午", "早上", "早晨", "凌晨", "am", "a.m.":
		if hour == 12 {
			hour = 0
		}
	case "中午":
		if hour >= 1 && hour <= 6 {
			hour += 12
		}
	}
	return hour
}

// parseTitleDueFor applies the user's setting: when automatic title date
// parsing is on, it returns the due date named by title.
func (u *uiApp) parseTitleDueFor(title string) (time.Time, bool) {
	if !u.app.Settings.ParseTitleDates {
		return time.Time{}, false
	}
	return parseTitleDue(title, time.Now())
}

// titleDateSpan returns the rune span of the date or time recognized in
// text, unless parsing is off or the user cancelled recognition of the date
// expression offText. The cancellation holds while that expression stays in
// the text; once it is deleted, a new date can be recognized again.
func (u *uiApp) titleDateSpan(text, offText string) (int, int, bool) {
	if !u.app.Settings.ParseTitleDates || strings.TrimSpace(text) == "" || (offText != "" && strings.Contains(text, offText)) {
		return 0, 0, false
	}
	start, end, _, ok := titleDueSpan(text, time.Now())
	return start, end, ok
}

// clearTitleDateOff drops a cancellation once the cancelled date expression
// is no longer in the text, so typing a new date recognizes it again.
func (u *uiApp) clearTitleDateOff(offText *string, text string) {
	if *offText != "" && !strings.Contains(text, *offText) {
		*offText = ""
	}
}

// titleDateHighlight paints a background highlight behind the recognized
// date span of an input. fontSize, weight, padLeft and top describe the
// input's text metrics; top is true for a multi-line title that starts at
// the top of its box. The chip gets padding, and a little more on the right
// when text follows, so the next words stay clear of the highlighted date.
func (u *uiApp) titleDateHighlight(c *ui.Context, in ui.Element, text, offText string, fontSize float32, weight int, padLeft float32, top bool) ui.Element {
	start, end, ok := u.titleDateSpan(text, offText)
	if !ok {
		return in
	}
	runes := []rune(text)
	if start < 0 {
		start = 0
	}
	if end > len(runes) {
		end = len(runes)
	}
	if start >= end {
		return in
	}
	prefix := string(runes[:start])
	target := string(runes[start:end])
	pw, _ := c.MeasureText(0, ui.Span{Text: prefix, Size: fontSize, Weight: weight})
	tw, th := c.MeasureText(0, ui.Span{Text: target, Size: fontSize, Weight: weight})
	if tw <= 0 || th <= 0 {
		return in
	}
	bg := c.Theme().Accent.Alpha(0.22)
	in = in.Draw(func(p *ui.Painter, r ui.Rect) {
		y := r.Y + (r.H-th)/2
		if top {
			y = r.Y + 2
		}
		p.Fill(ui.Rect{X: r.X + padLeft + pw - 3, Y: y - 2, W: tw + 5, H: th + 4}, bg, 4)
	})
	return in
}

// titleDateCancelled reports whether title still contains the date
// expression whose recognition was cancelled.
func titleDateCancelled(offText, title string) bool {
	return offText != "" && strings.Contains(title, offText)
}

// separateTitleDate inserts a space after a recognized date when the title
// continues directly with other text, so the highlighted date does not touch
// the following words. It returns the updated selection for the insertion.
func (u *uiApp) separateTitleDate(text, offText string, selStart, selEnd int) (string, int, int, bool) {
	start, end, ok := u.titleDateSpan(text, offText)
	if !ok {
		return text, selStart, selEnd, false
	}
	_ = start
	runes := []rune(text)
	if end <= 0 || end >= len(runes) || unicode.IsSpace(runes[end]) {
		return text, selStart, selEnd, false
	}
	next := make([]rune, 0, len(runes)+1)
	next = append(next, runes[:end]...)
	next = append(next, ' ')
	next = append(next, runes[end:]...)
	if selStart >= end {
		selStart++
	}
	if selEnd >= end {
		selEnd++
	}
	return string(next), selStart, selEnd, true
}

// titleForNewTodo splits typed text into the stored title and a due date
// recognized in it. A recognized date is removed from the title and returned
// as due; when skipDate is set the date words stay in the title.
func (u *uiApp) titleForNewTodo(text string, skipDate bool) (string, time.Time, bool) {
	title := strings.TrimSpace(text)
	if skipDate || !u.app.Settings.ParseTitleDates {
		return title, time.Time{}, false
	}
	start, end, due, ok := titleDueSpan(text, time.Now())
	if !ok {
		return title, time.Time{}, false
	}
	runes := []rune(text)
	stripped := strings.TrimSpace(string(runes[:start]) + string(runes[end:]))
	if stripped == "" {
		stripped = title
	}
	return stripped, due, true
}
