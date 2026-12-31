package contextengine

// 文件职责：统一检索结果与请求笔记排序。使用：只读当前工作区快照。
// 边界：匹配分数仅决定顺序，不将推断升级为授权或实时观察。
import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// hit 职责：区分命中质量和来源优先级；使用：先按短语，再按有效来源排序；边界：随机引用不得优先于实际版本。
type hit struct {
	i                             item
	tier, priority, overlap, span int
	key                           string
}

// retrieval 职责：统一查询词和完整短语；使用：同一检索循环只分析一次；边界：不解析业务意图。
type retrieval struct {
	needle  string
	terms   map[string]bool
	phrases []string
}

// queryFor 职责：从显式分隔的原句提取关键词；使用：不同文字系统共用；边界：不修改原记忆或写工具参数。
func queryFor(text string) retrieval {
	q := retrieval{needle: strings.ToLower(strings.TrimSpace(text)), terms: tokens(text)}
	for _, piece := range strings.FieldsFunc(prefix(q.needle, 1024), func(r rune) bool { return unicode.IsPunct(r) && r != '_' && r != '-' || unicode.IsSymbol(r) }) {
		piece = strings.TrimSpace(piece)
		if n := utf8.RuneCountInString(piece); n >= 2 && n <= 128 && len(q.phrases) < 16 {
			q.phrases = append(q.phrases, piece)
		}
	}
	return q
}

// match 职责：优先整句、连续原文和命中的有效笔记；边界：单个泛用词只供显式搜索探索。
func (q retrieval) match(i item) hit {
	out := hit{i: i}
	if i.Kind == "memory" {
		out.priority = 2
	}
	if i.Kind == "history" {
		out.priority = -1
	}
	out.overlap = similarity(i.Text, q.terms)
	if out.overlap == 0 && len(q.terms) > 0 && len(q.phrases) < 2 && !strings.Contains(strings.ToLower(i.Text), q.needle) {
		return out
	}
	raw := strings.ToLower(strings.TrimSpace(i.Text))
	switch {
	case q.needle == "":
		return out
	case raw == q.needle:
		out.tier = 4
	case strings.Contains(raw, q.needle):
		out.tier = 3
	default:
		for _, phrase := range q.phrases {
			if strings.Contains(raw, phrase) {
				out.tier = 2
				out.span = max(out.span, utf8.RuneCountInString(phrase))
			}
		}
		if out.tier == 0 && out.overlap > 0 {
			out.tier = 1
		}
	}
	if out.tier > 0 {
		out.key = strings.Join(strings.Fields(raw), " ")
	}
	return out
}

// compareHits 职责：同级偏好当前、准确且短的正文；边界：不以随机 UUID 决定业务排序。
func compareHits(a, b hit) int {
	return cmp.Or(cmp.Compare(b.tier, a.tier), cmp.Compare(b.priority, a.priority), cmp.Compare(b.span, a.span),
		cmp.Compare(b.overlap, a.overlap), cmp.Compare(boolInt(b.i.Pinned), boolInt(a.i.Pinned)), cmp.Compare(b.i.Revision, a.i.Revision),
		cmp.Compare(len(a.i.Text), len(b.i.Text)), strings.Compare(a.key, b.key), strings.Compare(a.i.Source, b.i.Source), strings.Compare(a.i.Ref, b.i.Ref))
}

// distinct 职责：按稳定顺序折叠同文跨源副本；使用：生成分页快照及投影之前；边界：不合并数值不同的相似正文或不同契约。
func distinct(hits []hit) []hit {
	slices.SortFunc(hits, compareHits)
	seen := map[string]bool{}
	return slices.DeleteFunc(hits, func(m hit) bool {
		key := m.key
		if m.i.Kind == "capability" || m.i.Kind == "skill" {
			key = stringID(m.i.Kind, m.i.Source)
		}
		if seen[key] {
			return true
		}
		seen[key] = true
		return false
	})
}

// visible 职责：实时排除系统控制项和旧版本；使用：召回、读页和游标恢复共用；边界：只在授权工作区内检索。
func (w *workspace) visible(i item) bool {
	if i.Archived || i.Freshness == "objective" || strings.TrimSpace(i.Text) == "" || !w.canSearch(i) {
		return false
	}
	if i.Kind != "memory" {
		return true
	}
	if d, ok := w.documents[i.Ref]; ok {
		// 检查点仅作阶段恢复，不能当成用户笔记。已恢复的笔记受热工作区的释放和归档制约。
		if d.Kind != "memory" {
			return false
		}
		for _, v := range w.memory.items {
			if v.Text == i.Text && v.Freshness != "objective" {
				return false
			}
		}
	}
	return w.options["workingMemory"]
}

// nearestNote 职责：只在单一、明确、完整可用的来源时提前给出一条笔记；边界：不把弱命中或竞争条目注入为唯一来源。
func (w *workspace) nearestNote(q retrieval) (item, bool) {
	if !w.options["workingMemory"] || !w.options["localRecall"] || q.needle == "" || utf8.RuneCountInString(q.needle) < 2 {
		return item{}, false
	}
	var notes []hit
	add := func(i item) {
		if i.Kind != "memory" || !w.visible(i) {
			return
		}
		m := q.match(i)
		if m.tier >= 3 || m.overlap > 0 && strongOverlap(q.needle, i.Text) {
			notes = append(notes, m)
		}
	}
	for _, i := range w.memory.items {
		add(i)
	}
	for ref, d := range w.documents {
		if d.Kind == "memory" {
			add(w.refs[ref])
		}
	}
	notes = distinct(notes)
	if len(notes) != 1 || len(notes[0].i.Text) > 1024 {
		return item{}, false
	}
	return notes[0].i, true
}

// strongOverlap 职责：对不带引号的自然问题核对相邻片段；使用：完整标题，或两个互不重合的强片段。
// 边界：不以语言、词典、工具名控制录取。单个连续短语不拆成两个支持点，长串重复字符不累积独立支持。
func strongOverlap(question, body string) bool {
	if question == "" || body == "" {
		return false
	}
	text := []rune(strings.ToLower(prefix(body, 8192)))
	query := []rune(strings.ToLower(prefix(question, 1024)))
	// 取原始首段作为可选标题，仅认可完整独立段。
	headings := strings.FieldsFunc(string(text), func(r rune) bool { return unicode.IsPunct(r) || unicode.IsSymbol(r) || unicode.IsSpace(r) })
	if len(headings) > 0 {
		title := headings[0]
		if utf8.RuneCountInString(title) >= 4 && strings.Contains(string(query), title) {
			return true
		}
	}
	// 为正文中的相邻双字记录有限起点，长度不足时不匹配。标点和数字单独出现不作为证据。
	positions := map[[2]rune][]int{}
	for n := 1; n < len(text); n++ {
		if !unicode.IsLetter(text[n]) || !unicode.IsLetter(text[n-1]) {
			continue
		}
		k := [2]rune{text[n-1], text[n]}
		if len(positions[k]) < 16 {
			positions[k] = append(positions[k], n-1)
		}
	}
	used := make([]bool, len(text))
	count, total := 0, 0
	for n := 0; n+1 < len(query); {
		start, longest := 0, 0
		for _, pos := range positions[[2]rune{query[n], query[n+1]}] {
			size := 0
			for size < 64 && pos+size < len(text) && n+size < len(query) && !used[pos+size] && query[n+size] == text[pos+size] && unicode.IsLetter(query[n+size]) {
				size++
			}
			if size > longest {
				start, longest = pos, size
			}
		}
		if longest < 2 {
			n++
			continue
		}
		for k := start; k < start+longest; k++ {
			used[k] = true
		}
		n += longest
		total += longest - 1
		count++
		if count >= 2 && total >= 4 {
			return true
		}
	}
	return false
}
