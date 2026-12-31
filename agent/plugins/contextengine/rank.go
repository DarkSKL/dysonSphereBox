package contextengine

// 文件职责：从当前可见声明建立本地文本倒排。使用：每次授权变更重新构造。边界：分词只影响发现，不改写业务参数。
import (
	h "DysonSphereBox/agent/harness"
	"cmp"
	"context"
	"math/bits"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// terms 职责：保留完整标识和相邻中文二字；边界：限制目录极端长文本。
func terms(s string, emit func(string)) {
	var last rune
	var start int
	flush := func(end int) {
		if start < end {
			raw := s[start:end]
			emit(strings.ToLower(raw))
			for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return r == '_' || r == '-' || r == '.' }) {
				if part != raw {
					emit(strings.ToLower(part))
				}
			}
		}
	}
	for offset, r := range s {
		if unicode.Is(unicode.Han, r) {
			flush(offset)
			if last != 0 {
				emit(string([]rune{last, r}))
			}
			emit(string(r))
			last = r
			start = offset + utf8.RuneLen(r)
			continue
		}
		last = 0
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-' && r != '.' {
			flush(offset)
			start = offset + utf8.RuneLen(r)
		}
	}
	flush(len(s))
}

func tokens(s string) map[string]bool {
	set := map[string]bool{}
	terms(prefix(s, 1024), func(k string) {
		if len(set) < 256 {
			set[k] = true
		}
	})
	if len([]rune(s)) > 1 {
		for k := range set {
			if len([]rune(k)) == 1 && len(k) > 1 {
				delete(set, k)
			}
		}
	}
	return set
}
func similarity(s string, q map[string]bool) int {
	seen := map[string]bool{}
	terms(prefix(s, 8192), func(k string) {
		if q[k] {
			seen[k] = true
		}
	})
	return len(seen)
}

type posting struct{ index, mask int }
type directory map[string][]posting

func index(ctx context.Context, list []h.ContextCandidate, skill bool) directory {
	d := directory{}
	for i, c := range list {
		if ctx.Err() != nil {
			break
		}
		add := func(text string, bit int) {
			terms(prefix(text, 4096), func(k string) {
				rows := d[k]
				if n := len(rows); n > 0 && rows[n-1].index == i {
					rows[n-1].mask |= bit
				} else {
					d[k] = append(rows, posting{i, bit})
				}
			})
		}
		add(c.ID+" "+c.DisplayName+" "+c.ToolName, 1)
		add(c.Description+" "+strings.Join(c.Tags, " "), 2)
		add(c.Group+" "+c.Provider+" "+strings.Join(c.Dependencies, " "), 4)
		add(c.Schema, 8)
		if skill {
			add(c.Markdown, 16)
		}
	}
	return d
}

type rank struct {
	id, group                       string
	tier, hits, fields, usage, cost int
	exact, focus                    bool
}

func (w *workspace) rank(goal string, focus string) []rank {
	scores := make([]rank, len(w.catalog))
	query := strings.ToLower(strings.TrimSpace(goal))
	for term := range tokens(goal) {
		for _, p := range w.index[term] {
			r := &scores[p.index]
			r.hits++
			r.fields |= p.mask
		}
	}
	out := []rank{}
	for n, c := range w.catalog {
		if c.Kind == h.ContextMemory || c.ID == "" {
			continue
		}
		r := scores[n]
		r.id, r.group, r.cost = c.ID, c.Group, c.Bytes
		r.exact = query != "" && (strings.EqualFold(c.DisplayName, query) || strings.EqualFold(c.ToolName, query) || strings.EqualFold(c.ID, query))
		r.focus = focus != "" && c.DisplayName != "" && strings.Contains(focus, c.DisplayName)
		named := mentions(query, c.ToolName) || mentions(query, c.ID) || utf8.RuneCountInString(c.DisplayName) >= 2 && strings.Contains(query, strings.ToLower(c.DisplayName))
		switch {
		case named || r.exact:
			r.tier = 4
		case r.fields&3 == 3:
			r.tier = 3
		case r.fields&3 != 0:
			r.tier = 2
		case r.fields != 0 || r.focus:
			r.tier = 1
		}
		if w.options["passiveLearning"] {
			r.usage = w.counts[c.ID]
		}
		r.fields = bits.OnesCount(uint(r.fields))
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b rank) int {
		return cmp.Or(cmp.Compare(b.tier, a.tier), cmp.Compare(b.hits, a.hits), cmp.Compare(b.fields, a.fields), cmp.Compare(boolInt(b.focus), boolInt(a.focus)), cmp.Compare(b.usage, a.usage), cmp.Compare(a.cost, b.cost), strings.Compare(a.id, b.id))
	})
	return out
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
