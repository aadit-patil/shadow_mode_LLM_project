package prettylog

import (
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

const (
	width      = 72
	ruleLight  = "─"
	ruleHeavy  = "═"
)

// EvalSummary is a human-readable block for Strategy-1 compare results.
type EvalSummary struct {
	RequestID        string
	MatchStatus      string
	Strategy         string
	PrimaryModel     string
	CandidateModel   string
	PrimaryLatencyMs int64
	CandidateLatencyMs int64
	PrimaryOutput    string
	CandidateOutput  string
	DiffFields       []string
	CandidateError   string
}

func (s EvalSummary) Write(w io.Writer) {
	status := strings.ToUpper(s.MatchStatus)
	if status == "" {
		status = "INCOMPLETE"
	}

	var b strings.Builder
	b.WriteString("\n")
	b.WriteString(banner("SHADOW EVAL · "+status, ruleHeavy))
	b.WriteString(kv("request_id", s.RequestID))
	b.WriteString(kv("strategy", s.Strategy))
	b.WriteString(kv("match", status))
	if len(s.DiffFields) > 0 {
		b.WriteString(kv("diff_fields", strings.Join(s.DiffFields, ", ")))
	}
	if s.CandidateError != "" {
		b.WriteString(kv("candidate_error", s.CandidateError))
	}
	b.WriteString(banner("PRIMARY", ruleLight))
	b.WriteString(kv("model", s.PrimaryModel))
	b.WriteString(kv("latency", fmt.Sprintf("%d ms", s.PrimaryLatencyMs)))
	b.WriteString(sectionBody(s.PrimaryOutput))
	b.WriteString(banner("CANDIDATE", ruleLight))
	b.WriteString(kv("model", s.CandidateModel))
	b.WriteString(kv("latency", fmt.Sprintf("%d ms", s.CandidateLatencyMs)))
	b.WriteString(sectionBody(s.CandidateOutput))
	b.WriteString(strings.Repeat(ruleHeavy, width))
	b.WriteString("\n\n")
	_, _ = io.WriteString(w, b.String())
}

func banner(title string, ch string) string {
	title = " " + strings.TrimSpace(title) + " "
	pad := width - utf8.RuneCountInString(title)
	if pad < 4 {
		pad = 4
	}
	left := pad / 2
	right := pad - left
	return strings.Repeat(ch, left) + title + strings.Repeat(ch, right) + "\n"
}

func kv(key, val string) string {
	return fmt.Sprintf("  %-16s %s\n", key+":", val)
}

func sectionBody(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return "  (empty)\n"
	}
	var b strings.Builder
	b.WriteString("  ┌─ output\n")
	for _, line := range strings.Split(wrap(text, width-4), "\n") {
		b.WriteString("  │ ")
		b.WriteString(line)
		b.WriteString("\n")
	}
	b.WriteString("  └─\n")
	return b.String()
}

func wrap(s string, max int) string {
	if max < 16 {
		max = 16
	}
	words := strings.Fields(s)
	if len(words) == 0 {
		return s
	}
	var (
		lines []string
		cur   strings.Builder
	)
	for _, w := range words {
		if cur.Len() == 0 {
			cur.WriteString(w)
			continue
		}
		if cur.Len()+1+len(w) > max {
			lines = append(lines, cur.String())
			cur.Reset()
			cur.WriteString(w)
			continue
		}
		cur.WriteByte(' ')
		cur.WriteString(w)
	}
	if cur.Len() > 0 {
		lines = append(lines, cur.String())
	}
	return strings.Join(lines, "\n")
}

// Truncate shortens strings for compact slog lines.
func Truncate(s string, max int) string {
	s = strings.TrimSpace(s)
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[:max] + "…"
}
