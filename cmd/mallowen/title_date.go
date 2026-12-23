//go:build darwin || windows || linux

package main

import (
	"regexp"
	"strconv"
	"strings"
	"time"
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
	loc := now.Location()
	if m := reCNFullDate.FindStringSubmatch(text); m != nil {
		y, _ := strconv.Atoi(m[1])
		mo, _ := strconv.Atoi(m[2])
		d, _ := strconv.Atoi(m[3])
		if t, ok := makeDate(y, mo, d, loc); ok {
			return t, true
		}
	}
	if m := reISODate.FindStringSubmatch(text); m != nil {
		y, _ := strconv.Atoi(m[1])
		mo, _ := strconv.Atoi(m[2])
		d, _ := strconv.Atoi(m[3])
		if t, ok := makeDate(y, mo, d, loc); ok {
			return t, true
		}
	}
	if m := reSlashDate.FindStringSubmatch(text); m != nil {
		mo, _ := strconv.Atoi(m[1])
		d, _ := strconv.Atoi(m[2])
		if m[3] != "" {
			y, _ := strconv.Atoi(m[3])
			if y < 100 {
				y += 2000
			}
			if t, ok := makeDate(y, mo, d, loc); ok {
				return t, true
			}
		} else if t, ok := resolveMonthDay(mo, d, now); ok {
			return t, true
		}
	}
	if m := reCNMonthDay.FindStringSubmatch(text); m != nil {
		mo, _ := strconv.Atoi(m[1])
		d, _ := strconv.Atoi(m[2])
		if t, ok := resolveMonthDay(mo, d, now); ok {
			return t, true
		}
	}
	if m := reEnglishMD.FindStringSubmatch(text); m != nil {
		mo := monthNumber(m[1])
		d, _ := strconv.Atoi(m[2])
		if m[3] != "" {
			y, _ := strconv.Atoi(m[3])
			if t, ok := makeDate(y, mo, d, loc); ok {
				return t, true
			}
		} else if t, ok := resolveMonthDay(mo, d, now); ok {
			return t, true
		}
	}
	if m := reEnglishDM.FindStringSubmatch(text); m != nil {
		d, _ := strconv.Atoi(m[1])
		mo := monthNumber(m[2])
		if m[3] != "" {
			y, _ := strconv.Atoi(m[3])
			if t, ok := makeDate(y, mo, d, loc); ok {
				return t, true
			}
		} else if t, ok := resolveMonthDay(mo, d, now); ok {
			return t, true
		}
	}
	if m := reCNRelative.FindStringSubmatch(text); m != nil {
		offset := map[string]int{"今天": 0, "今日": 0, "明天": 1, "明日": 1, "后天": 2, "大后天": 3, "昨天": -1, "昨日": -1}[m[1]]
		return dayOnly(now.AddDate(0, 0, offset), loc), true
	}
	if m := reENRelative.FindStringSubmatch(text); m != nil {
		offset := map[string]int{"today": 0, "tomorrow": 1, "day after tomorrow": 2, "yesterday": -1}[m[1]]
		return dayOnly(now.AddDate(0, 0, offset), loc), true
	}
	if m := reCNWeekday.FindStringSubmatch(text); m != nil {
		return weekdayDate(now, cnWeekday(m[2]), m[1])
	}
	if m := reENWeekday.FindStringSubmatch(text); m != nil {
		return weekdayDate(now, enWeekday(m[2]), m[1])
	}
	return time.Time{}, false
}

// titleTime finds the time of day a title names.
func titleTime(text string, hasDate bool) (int, int, bool) {
	if m := reCNClock.FindStringSubmatch(text); m != nil {
		hour, okH := parseClockNumber(m[2])
		if okH {
			minute, okM := 0, true
			switch {
			case m[3] != "":
				minute = 30
			case m[4] != "":
				minute = 15
			case m[5] != "":
				minute = 45
			case m[6] != "":
				minute, okM = parseClockNumber(m[6])
			}
			if okM && minute >= 0 && minute <= 59 {
				// "一点建议" is not 1 o'clock; a Chinese numeral hour
				// needs a period, a minute or a date around it.
				digits := isDigits(m[2])
				if digits || m[1] != "" || m[3] != "" || m[4] != "" || m[5] != "" || m[6] != "" || hasDate {
					hour = applyPeriod(hour, m[1])
					if hour >= 0 && hour <= 23 {
						return hour, minute, true
					}
				}
			}
		}
	}
	if m := reColonTime.FindStringSubmatch(text); m != nil {
		hour, _ := strconv.Atoi(m[2])
		minute, _ := strconv.Atoi(m[3])
		hour = applyPeriod(hour, m[1])
		hour = applyPeriod(hour, strings.ToLower(m[4]))
		if hour >= 0 && hour <= 23 && minute >= 0 && minute <= 59 {
			return hour, minute, true
		}
	}
	if m := reAMPM.FindStringSubmatch(text); m != nil {
		hour, _ := strconv.Atoi(m[1])
		minute := 0
		if m[2] != "" {
			minute, _ = strconv.Atoi(m[2])
		}
		hour = applyPeriod(hour, strings.ToLower(m[3]))
		if hour >= 0 && hour <= 23 && minute >= 0 && minute <= 59 {
			return hour, minute, true
		}
	}
	return 0, 0, false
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
