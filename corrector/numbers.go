package corrector

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Match a complete candidate before deciding whether to change it. In
// particular, don't retry smaller substrings of malformed unit sequences.
const (
	numerals       = `0123456789０１２３４５６７８９零〇一二三四五六七八九两兩幺壹贰貳叁參肆伍陆陸柒捌玖十百千万亿拾佰仟萬億`
	integerPattern = `[` + numerals + `]+`
	valuePattern   = `(?:[正负負][ \t]*)?` + integerPattern + `(?:[ \t]*[点點.．][ \t]*` + integerPattern + `)*`
)

// Consume fixed phrases that span several candidate numbers in one pass.
const fixedPhrases = `一分为二|一日三餐|四分五裂|十有八九|八九不离十|三天两头|一天到晚|三番五次|五花八门|一举两得|一成不变|三心二意|一心一意|九牛一毛|一模一样|一点一滴|三点一线`

var numberPattern = regexp.MustCompile(`(` + fixedPhrases + `)|` + valuePattern + `(?:[ \t]*分之[ \t]*` + valuePattern + `)?`)

// EndsInNumeral recognizes a possible numeric suffix before normalization.
func EndsInNumeral(text string) bool {
	r, _ := utf8.DecodeLastRuneInString(text)
	return strings.ContainsRune(numerals, r)
}

var spokenDigits = strings.NewReplacer(
	"零", "0", "〇", "0", "一", "1", "幺", "1", "二", "2", "两", "2", "兩", "2", "三", "3", "四", "4",
	"五", "5", "六", "6", "七", "7", "八", "8", "九", "9",
	"壹", "1", "贰", "2", "貳", "2", "叁", "3", "參", "3", "肆", "4", "伍", "5", "陆", "6", "陸", "6", "柒", "7", "捌", "8", "玖", "9",
	"０", "0", "１", "1", "２", "2", "３", "3", "４", "4", "５", "5", "６", "6", "７", "7", "８", "8", "９", "9",
	"拾", "十", "佰", "百", "仟", "千", "萬", "万", "億", "亿", "點", "点", "．", ".",
	"正", "+", "负", "-", "負", "-", " ", "", "\t", "",
)

// ConvertChineseNumbers rewrites spoken numbers in final ASR text only. Keep
// punctuation, whitespace outside a number, and uncertain expressions intact.
func ConvertChineseNumbers(text string) string {
	var out strings.Builder
	last := 0
	for _, span := range numberPattern.FindAllStringSubmatchIndex(text, -1) {
		if span[2] >= 0 { // protected phrase
			continue
		}
		start, end := span[0], span[1]
		raw := text[start:end]
		if len(raw) == utf8.RuneCountInString(raw) { // already ASCII, including IPs and versions
			continue
		}
		// Leave a verb ending or a metric prefix outside the number, e.g.
		// 修正一点五、登陆十次、二点五千瓦.
		if (strings.HasPrefix(raw, "正") && hasSuffix(text[:start], "修", "校", "更", "纠", "改", "反", "真")) ||
			(hasPrefix(raw, "陆", "陸") && hasSuffix(text[:start], "登", "着", "大")) {
			_, size := utf8.DecodeRuneInString(raw)
			start += size
			start += len(text[start:end]) - len(strings.TrimLeft(text[start:end], " \t"))
		}
		if strings.HasSuffix(raw, "千") && hasPrefix(text[end:], "克", "米", "瓦", "赫", "焦", "帕") {
			end -= len("千")
		}
		if start >= end {
			continue
		}
		left, right := text[:start], text[end:]
		raw = text[start:end]
		word := spokenDigits.Replace(raw)
		if !numericContext(raw, word, left, right) {
			continue
		}
		value, ok := spokenValue(word, left, right)
		if !ok || value == raw {
			continue
		}
		out.WriteString(text[last:start])
		out.WriteString(value)
		last = end
	}
	if last == 0 {
		return text
	}
	out.WriteString(text[last:])
	return out.String()
}

func hasPrefix(s string, options ...string) bool {
	for _, option := range options {
		if strings.HasPrefix(s, option) {
			return true
		}
	}
	return false
}

func hasSuffix(s string, options ...string) bool {
	for _, option := range options {
		if strings.HasSuffix(s, option) {
			return true
		}
	}
	return false
}

// A unit immediately following a digit isn't always a measure word. Check
// the original spelling, e.g. don't rewrite the 零 in 零件.
var nonNumericSuffixes = map[string][]string{
	"零":   {"件", "时差", "星", "售", "散"},
	"一":   {"起", "下", "样", "些", "般", "直", "切", "定", "致", "共", "种程度", "时半会", "本正经", "块儿", "行人", "步到位"},
	"二":   {"次元", "分法", "分查找", "分搜索"},
	"三":   {"角形", "角函数", "角洲", "角板", "角架"},
	"一一":  {"对应", "列举", "说明", "检查", "处理", "列出", "解决", "下", "个", "点"},
	"一点一": {"点"},
	"五一":  {"劳动节", "假期", "节"},
	"五四":  {"青年节"},
	"三五":  {"天", "个", "年", "次", "人"},
}

func numericContext(raw, word, left, right string) bool {
	if hasPrefix(right, nonNumericSuffixes[raw]...) {
		return false
	}
	switch raw {
	case "一":
		if hasSuffix(left, "上", "下", "另", "每", "同", "这", "那") && hasPrefix(right, "个", "次", "步", "页", "种", "条", "天", "周") {
			return false
		}
	case "十一", "十二":
		if strings.HasSuffix(left, "双") || strings.HasPrefix(right, "国庆") {
			return false
		}
	case "十":
		if strings.HasPrefix(right, "分") && !hasPrefix(right, "分钟", "分米", "分贝") && !hasSuffix(left, "得", "满分", "打了") {
			return false // 十分感谢
		}
	}
	if hasPrefix(right, "几", "幾") || (hasSuffix(left, "几", "幾") && hasPrefix(word, "十", "百", "千", "万", "亿")) {
		return false
	}
	before, _ := utf8.DecodeLastRuneInString(left)
	after, _ := utf8.DecodeRuneInString(right)
	measure := strings.ContainsRune("年月日号时分秒天周岁个只位件台张本次条行列页章节步套种层名家场组块瓶杯份笔辆项元角毛倍折成度米克斤吨升寸兆人核趟遍级%％‰", after) ||
		hasPrefix(right, "公里", "公斤", "小时", "毫秒", "毫升", "厘米", "千克", "千米", "千瓦", "千赫", "千焦", "千帕", "美元", "人民币", "字节", "线程", "进程", "GB", "MB", "ms", "kg")
	if len(word) >= 2 && word[0] >= '1' && word[0] <= '8' && word[1] == word[0]+1 && !hasSuffix(left, "第", "编号", "代码") {
		// 两三天、七八个、三四万 are estimates, not 23, 78 or 340000.
		if (len(word) == 2 && measure || hasPrefix(word[2:], "万", "亿")) && !strings.ContainsAny(raw, "0123456789０１２３４５６７８９") {
			return false
		}
	}
	// A lone digit in prose often belongs to a word. Require boundaries,
	// a numeric cue or a measure word, not just a digit.
	if len(word) != 1 && word != "十" {
		return true
	}
	if hasSuffix(left, "星期", "礼拜", "禮拜", "周", "週") || (before == '第' && hasPrefix(right, "时间", "方", "人称", "印象", "优先")) {
		return false
	}
	if hasPrefix(right, "点", "點") {
		return word != "1" || before == '第' || timeContext(left) || hasPrefix(right, "点钟", "点半", "點鐘", "點半")
	}
	if measure || hasSuffix(left, "第", "编号", "数字", "数值", "版本", "密码", "输入", "取值", "等于", "设为", "改为", "设置为", "加", "减", "乘", "乘以", "除以", "比", "到", "至", "零下") ||
		hasPrefix(right, "加", "减", "乘", "除以", "等于", "比", "到", "至") {
		return true
	}
	if !unicode.IsLetter(after) && hasSuffix(left, "是", "为", "写成", "调成", "改成", "输入的", "值取") {
		return true
	}
	return !unicode.IsLetter(before) && !unicode.IsLetter(after)
}

func timeContext(left string) bool {
	return hasSuffix(left, "凌晨", "清晨", "早上", "上午", "中午", "下午", "傍晚", "晚上", "今晚", "明早", "北京时间", "时间是")
}

func spokenValue(word, left, right string) (string, bool) {
	sign := ""
	if hasPrefix(word, "+", "-") {
		sign, word = word[:1], word[1:]
	}
	den, num, fraction := strings.Cut(word, "分之")
	if !fraction {
		v, ok := decimal(word, left, right)
		return sign + v, ok
	}
	if hasPrefix(num, "+", "-") {
		if sign != "" {
			return "", false
		}
		sign, num = num[:1], num[1:]
	}
	if num == "百" { // 百分之百
		num = "100"
	}
	v, ok := decimal(num, "", "")
	if !ok {
		return "", false
	}
	switch den {
	case "百":
		return sign + v + "%", true
	case "千":
		return sign + v + "‰", true
	case "万":
		return sign + v + "‱", true
	}
	d, ok := integer(den)
	return sign + v + "/" + d, ok && strings.Trim(d, "0") != ""
}

func decimal(word, left, right string) (string, bool) {
	parts := strings.Split(strings.ReplaceAll(word, "点", "."), ".")
	if len(parts) == 1 {
		return integer(word)
	}
	// A version or IP can mix digit sequences and spoken integers, e.g.
	// 零点二十点零, 一百九十二点一六八点零点一.
	if len(parts) > 2 || hasSuffix(left, "版本", "版本号", "v", "V") ||
		(strings.Contains(word, ".") && strings.Contains(parts[1], "十") && !strings.ContainsAny(parts[1], "百千万亿")) {
		for i, part := range parts {
			v, ok := integer(part)
			if !ok {
				return "", false
			}
			parts[i] = v
		}
		return strings.Join(parts, "."), true
	}
	whole, ok := integer(parts[0])
	if !ok {
		return "", false
	}
	// 两点三十分 is a clock reading; 两点三分钟 is a duration.
	clock := timeContext(left) || hasPrefix(right, "刻", "开会", "出发", "见面") ||
		(strings.HasPrefix(right, "分") && !hasPrefix(right, "分钟", "分米", "分贝"))
	if strings.Contains(word, "点") && (clock || strings.Contains(parts[1], "十") && !strings.ContainsAny(parts[1], "百千万亿")) {
		minutes, valid := integer(parts[1])
		return whole + "点" + minutes, valid
	}
	frac := strings.TrimRight(parts[1], "十百千万亿")
	if !digitsOnly(frac) {
		return "", false
	}
	if frac == parts[1] {
		return whole + "." + frac, true
	}
	// Move the decimal point as text, even for long fractions and compound
	// scales like 三点五百万. The suffix must represent a power of ten.
	unit, ok := integer("1" + parts[1][len(frac):])
	if !ok || strings.TrimRight(unit, "0") != "1" {
		return "", false
	}
	shift := len(unit) - 1
	if len(frac) < shift {
		frac += strings.Repeat("0", shift-len(frac))
	}
	v := strings.TrimLeft(whole+frac[:shift], "0")
	if v == "" {
		v = "0"
	}
	if rest := strings.TrimRight(frac[shift:], "0"); rest != "" {
		v += "." + rest
	}
	return v, true
}

func digitsOnly(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

var scales = [...]struct {
	unit  string
	value int
}{
	{"亿", 100000000}, {"万", 10000}, {"千", 1000}, {"百", 100}, {"十", 10},
}

func integer(word string) (string, bool) {
	if digitsOnly(word) {
		return word, true // phone numbers, years, verification codes, leading zeros
	}
	n, ok := section(word, 0)
	return strconv.Itoa(n), ok
}

// Split at the highest remaining unit. Recursion is bounded by the five
// scales; a repeated unit or an out-of-order coefficient cannot be parsed.
func section(word string, start int) (int, bool) {
	if word == "" {
		return 0, true
	}
	for i := start; i < len(scales); i++ {
		u := scales[i]
		high, low, found := strings.Cut(word, u.unit)
		if !found {
			continue
		}
		if (high == "" || high == "0" && start > 0) && u.value == 10 {
			high = "1" // 十三, 一千零十二
		}
		a, valid := section(high, i+1)
		if !valid || a == 0 || (u.value <= 1000 && a > 9) || a > 99999999 {
			return 0, false
		}
		b, valid := section(low, i+1)
		if !valid || b >= u.value {
			return 0, false
		}
		if len(low) == 1 { // 一千二 → 1200, but 一千零二 → 1002
			b *= u.value / 10
		}
		return a*u.value + b, true
	}
	n, err := strconv.Atoi(word)
	return n, err == nil && n >= 0
}
