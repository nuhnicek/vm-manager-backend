package classes

import (
	"strings"
	"testing"
)

func TestParseRosterPlainList(t *testing.T) {
	rows, errs := ParseRoster("Jan.Novak@Skola.cz\neva.mala@skola.cz , Heslo12345\n\n")
	if len(errs) != 0 || len(rows) != 2 {
		t.Fatalf("rows=%v errs=%v", rows, errs)
	}
	if rows[0].Email != "jan.novak@skola.cz" || rows[0].Password != "" {
		t.Fatalf("row 0: %+v", rows[0])
	}
	if rows[1].Password != "Heslo12345" {
		t.Fatalf("row 1: %+v", rows[1])
	}
}

func TestParseRosterExcelExport(t *testing.T) {
	// Semicolon-separated with BOM and a header naming the columns in another order.
	text := "\ufeffJméno;Heslo;E-mail\nJan Novák;;jan@skola.cz\nEva;TajneHeslo1;eva@skola.cz\n"
	rows, errs := ParseRoster(text)
	if len(errs) != 0 || len(rows) != 2 {
		t.Fatalf("rows=%v errs=%v", rows, errs)
	}
	if rows[0].Email != "jan@skola.cz" || rows[1].Email != "eva@skola.cz" || rows[1].Password != "TajneHeslo1" {
		t.Fatalf("columns not mapped by header: %+v", rows)
	}
}

func TestParseRosterErrors(t *testing.T) {
	rows, errs := ParseRoster("ok@skola.cz\nnot-an-email\nok@skola.cz\nshort@skola.cz,abc\n\"Jan\" <jan@skola.cz>\n")
	if len(rows) != 1 {
		t.Fatalf("only the first valid line should be accepted: %+v", rows)
	}
	reasons := []string{}
	for _, e := range errs {
		reasons = append(reasons, e.Reason)
	}
	got := strings.Join(reasons, " | ")
	for _, want := range []string{"not a valid e-mail", "duplicate of line 1", "shorter than 8"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if len(errs) != 4 {
		t.Errorf("expected 4 errors (display-name address rejected too), got %d: %v", len(errs), errs)
	}
}

func TestParseRosterLimit(t *testing.T) {
	var b strings.Builder
	for i := 0; i < MaxImportRows+5; i++ {
		b.WriteString("s" + strings.Repeat("x", i%3) + string(rune('a'+i%26)) + "@x.cz\n")
	}
	// Make every line unique.
	lines := strings.Split(strings.TrimSpace(b.String()), "\n")
	for i := range lines {
		lines[i] = strings.Replace(lines[i], "@", "."+itoa(i)+"@", 1)
	}
	rows, errs := ParseRoster(strings.Join(lines, "\n"))
	if len(rows) != MaxImportRows || len(errs) != 1 {
		t.Fatalf("rows=%d errs=%d", len(rows), len(errs))
	}
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	s := ""
	for i > 0 {
		s = string(rune('0'+i%10)) + s
		i /= 10
	}
	return s
}

func TestGeneratePassword(t *testing.T) {
	a, _ := GeneratePassword()
	b, _ := GeneratePassword()
	if len(a) != 12 || a == b {
		t.Fatalf("%q %q", a, b)
	}
	if strings.ContainsAny(a, "0O1lI") {
		t.Fatalf("ambiguous characters in %q", a)
	}
}
