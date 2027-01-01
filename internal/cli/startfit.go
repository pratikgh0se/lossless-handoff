package cli

import (
	"fmt"
	"strings"

	"github.com/pratikgh0se/lossless-handoff/internal/owner"
)

const (
	blockMax  = 9899 // bytes of the whole start block (5.1)
	critMax   = 5200 // bytes of the section 4 lines (CRIT_BLOCK_MAX)
	linkedMax = 200  // bytes of the step 6 line
)

// projectEntries are the entries of one project in one section.
type projectEntries struct {
	id      int64
	prefix  string
	entries []startEntry
}

// startParts is what a start block can show, each list in its block order.
type startParts struct {
	question                 string // section 3, "" with no visible question
	asked                    startEntry
	questions                int
	critical                 []projectEntries // section 4: primary, common file, linked
	common                   []startEntry     // section 5
	notes                    string           // section 6, "" with no open note
	noted                    []startEntry
	openNotes                int
	important, normal, tasks []startEntry     // index groups 1 to 3
	linked                   []projectEntries // index group 4, last linked first
}

// section is the text of one section and the entries that it shows.
type section struct {
	text  string
	items []startEntry
}

// lines collects the lines of a section.
type lines struct {
	text  []string
	items []startEntry
}

func (l *lines) add(form string, line func(startEntry) string, entries ...startEntry) {
	for _, e := range entries {
		l.text = append(l.text, line(e))
		e.form = form
		l.items = append(l.items, e)
	}
}

// count adds the line that stands for k lines which are not shown.
func (l *lines) count(format string, k int) {
	if k > 0 {
		l.text = append(l.text, fmt.Sprintf(format, k))
	}
}

// under gives the section with its heading; a section with no line is left out.
func (l lines) under(heading string) []section {
	if len(l.text) == 0 {
		return nil
	}
	return []section{{heading + "\n" + strings.Join(l.text, "\n"), l.items}}
}

func criticalLine(e startEntry) string {
	// No marks here: a section 4 line is never longer than its md line (5.2).
	line := fmt.Sprintf("- %s [%s] %s", owner.Deliver(e.id), e.kind, owner.Deliver(e.text))
	if why := owner.Deliver(e.why); why != "" {
		line += " | why: " + why
	}
	return line
}

func commonLine(e startEntry) string {
	return fmt.Sprintf("- %s [%s] %s", owner.Deliver(e.id), e.kind, owner.Deliver(e.text)) + marks(e)
}

func indexLine(e startEntry) string {
	line := fmt.Sprintf("- %s [%s] %s", owner.Deliver(e.id), e.kind, cut(owner.Deliver(e.text), indexCut))
	if e.status == "proposed" {
		line += " (proposed)"
	}
	return line + marks(e)
}

// criticalSection applies the section 4 cut rule: linked projects, last linked
// first, then the common file. The primary lines are never cut.
func (b *startBlock) criticalSection(projects []projectEntries) []section {
	parts := make([]lines, len(projects))
	for i, p := range projects {
		parts[i].add("full", criticalLine, p.entries...)
	}
	all := func() (l lines) {
		for _, p := range parts {
			l.text = append(l.text, p.text...)
			l.items = append(l.items, p.items...)
		}
		return l
	}
	replace := func(i int, event string) {
		p := projects[i]
		if len(p.entries) == 0 || len(strings.Join(all().text, "\n")) <= critMax {
			return
		}
		prefix := owner.Deliver(p.prefix)
		parts[i] = lines{text: []string{fmt.Sprintf("- %s: %d critical entries not shown (pa list --project %s --priority critical)",
			prefix, len(p.entries), prefix)}}
		b.log(event, map[string]any{"project": p.prefix})
	}
	common := -1
	for i, p := range projects {
		switch {
		case p.id == 1:
			common = i
		case p.id != b.primaryID:
			replace(i, "linked_critical_cut")
		}
	}
	replace(common, "block_over")
	return all().under("Critical (always follow):")
}

// linkedLine is the one line of step 6 for all of group 4.
func linkedLine(linked []projectEntries) string {
	var list []string
	for _, p := range linked {
		if len(p.entries) > 0 {
			list = append(list, fmt.Sprintf("%s %d", owner.Deliver(p.prefix), len(p.entries)))
		}
	}
	if len(list) == 0 {
		return ""
	}
	line := func(shown string) string { return "- linked projects: " + shown + " (pa list --project <PREFIX>)" }
	out := line(strings.Join(list, ", "))
	for n := len(list) - 1; n > 0 && len(out) > linkedMax; n-- {
		out = line(strings.Join(list[:n], ", ") + ", …")
	}
	return out
}

// sectionsAt renders sections 2 to 7 after the given adaptive step, with m
// lines of group 1 and the first cut5 linked projects as count lines.
func (p startParts) sectionsAt(critical []section, step, m, cut5 int) []section {
	out := []section{{text: instructions}}
	switch {
	case p.question == "":
	case step >= 4:
		out = append(out, section{text: fmt.Sprintf("Waiting for the owner (%d): pa list --questions", p.questions)})
	default:
		out = append(out, section{p.question, []startEntry{p.asked}})
	}
	out = append(out, critical...)
	var common lines
	common.add("full", commonLine, p.common...)
	out = append(out, common.under("All projects (common file):")...)
	switch {
	case p.notes == "":
	case step >= 4:
		out = append(out, section{text: fmt.Sprintf("Open handoff notes:\n- %d open handoff notes (pa handoff list)", p.openNotes)})
	default:
		out = append(out, section{p.notes, p.noted})
	}

	var index lines
	if step >= 3 {
		index.add("line", indexLine, p.important[:m]...)
		index.count(`- %d more important entries (pa recall "<words>" or pa list --priority important)`, len(p.important)-m)
	} else {
		index.add("line", indexLine, p.important...)
	}
	if step >= 2 {
		index.count("- %d normal entries not listed (pa list --priority normal)", len(p.normal))
	} else {
		index.add("line", indexLine, p.normal...)
	}
	if step >= 3 {
		index.count("- %d open tasks (pa list --kind task)", len(p.tasks))
	} else {
		index.add("line", indexLine, p.tasks...)
	}
	if step >= 6 {
		if line := linkedLine(p.linked); line != "" {
			index.text = append(index.text, line)
		}
	} else {
		for i, l := range p.linked {
			if i < cut5 && len(l.entries) > 0 {
				prefix := owner.Deliver(l.prefix)
				index.text = append(index.text, fmt.Sprintf("- %s: %d entries not shown (pa list --project %s)",
					prefix, len(l.entries), prefix))
			} else {
				index.add("line", indexLine, l.entries...)
			}
		}
	}
	return append(out, index.under("Index (open one: pa show <id>):")...)
}

// size is the byte length of the block with these sections.
func (b *startBlock) size(sections []section) int {
	n := len(b.title) + len(" · ") + len("PA-R00000000")
	for _, s := range sections {
		n += len("\n\n") + len(s.text)
	}
	return n
}

// fit runs the adaptive steps of 5.2 until the block is inside blockMax, and
// sets the sections, items and step of the block. It gives the number of
// important lines that step 3 leaves out.
func (b *startBlock) fit(p startParts) (hidden int) {
	critical := b.criticalSection(p.critical)
	var sections []section
	cut5 := 0
	over := func() bool { return b.size(sections) > blockMax }
	// render puts back the lines of group 1 that fit, in score order.
	render := func() {
		sections = p.sectionsAt(critical, b.step, 0, cut5)
		if b.step < 3 {
			return
		}
		m := 0
		for ; m < len(p.important); m++ {
			next := p.sectionsAt(critical, b.step, m+1, cut5)
			if b.size(next) > blockMax {
				break
			}
			sections = next
		}
		hidden = len(p.important) - m
	}
	b.step = 1
	render()
	for step := 2; step <= 6 && over(); step++ {
		b.step = step
		if step != 5 {
			render()
			continue
		}
		for i := 0; i < len(p.linked) && over(); i++ {
			cut5 = i + 1
			if len(p.linked[i].entries) > 0 {
				b.log("linked_index_cut", map[string]any{"project": p.linked[i].prefix})
				render()
			}
		}
	}
	if over() { // a bug: keep the header and sections 2, 4 and 5 (5.2)
		var common lines
		common.add("full", commonLine, p.common...)
		sections = append([]section{{text: instructions}}, critical...)
		sections = append(sections, common.under("All projects (common file):")...)
		b.log("block_over", map[string]any{})
	}
	for _, s := range sections {
		b.sections = append(b.sections, s.text)
		b.items = append(b.items, s.items...)
	}
	return hidden
}
