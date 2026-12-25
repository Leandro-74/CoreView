package report

import (
	"fmt"
	"html"
	"strings"
	"time"
)

// RenderText renders the report for chat/plain-text channels.
// Telegram chunks it at 4096 runes in the notify layer.
func RenderText(r Report) string {
	var b strings.Builder
	b.WriteString(r.Title + "\n")
	fmt.Fprintf(&b, "Period: %s to %s (UTC)\n", r.PeriodStart.Format(time.RFC3339), r.PeriodEnd.Format(time.RFC3339))
	fmt.Fprintf(&b, "Generated: %s (UTC)\n", r.GeneratedAt.Format(time.RFC3339))
	for _, s := range r.Sections {
		b.WriteString("\n" + s.Heading + ":\n")
		for _, line := range s.Lines {
			b.WriteString(line + "\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// RenderHTML renders the report for email (multipart alternative
// alongside the text part). All dynamic text is escaped: device
// and rule names are untrusted telemetry-adjacent strings.
func RenderHTML(r Report) string {
	var b strings.Builder
	b.WriteString("<!doctype html><html><body>\n")
	fmt.Fprintf(&b, "<h1>%s</h1>\n", html.EscapeString(r.Title))
	fmt.Fprintf(&b, "<p>Period: %s to %s (UTC)<br>Generated: %s (UTC)</p>\n",
		html.EscapeString(r.PeriodStart.Format(time.RFC3339)),
		html.EscapeString(r.PeriodEnd.Format(time.RFC3339)),
		html.EscapeString(r.GeneratedAt.Format(time.RFC3339)))
	for _, s := range r.Sections {
		fmt.Fprintf(&b, "<h2>%s</h2><ul>\n", html.EscapeString(s.Heading))
		for _, line := range s.Lines {
			fmt.Fprintf(&b, "<li>%s</li>\n", html.EscapeString(line))
		}
		b.WriteString("</ul>\n")
	}
	b.WriteString("</body></html>\n")
	return b.String()
}
