package newsletter

import (
	"archive/zip"
	"bytes"
	"strconv"
	"testing"
)

func TestColIndex(t *testing.T) {
	cases := map[string]int{"A1": 0, "B7": 1, "Z2": 25, "AA3": 26, "AB1": 27, "": -1, "3": -1}
	for ref, want := range cases {
		if got := colIndex(ref); got != want {
			t.Errorf("colIndex(%q) = %d, want %d", ref, got, want)
		}
	}
}

func TestParseCSVDelimiterAndRows(t *testing.T) {
	// semicolon-separated, with a header
	rows := parseCSV([]byte("email;first name;last name\namira@example.com;Amira;B\nkarim@example.com;Karim;Z\n"))
	if len(rows) != 3 {
		t.Fatalf("expected 3 rows, got %d: %v", len(rows), rows)
	}
	if rows[1][0] != "amira@example.com" || rows[1][1] != "Amira" {
		t.Errorf("row 1 = %v", rows[1])
	}
	// comma-separated is the default
	c := parseCSV([]byte("a@b.com,Foo,Bar\n"))
	if len(c) != 1 || c[0][0] != "a@b.com" {
		t.Errorf("comma parse = %v", c)
	}
}

func TestDetectHeaderMapsColumns(t *testing.T) {
	// a header with email in a non-first column maps by name
	c, isHeader := detectHeader([]string{"last name", "first name", "email"})
	if !isHeader {
		t.Fatal("should detect a header with an email column")
	}
	if c.email != 2 || c.last != 0 || c.first != 1 {
		t.Errorf("header mapping = %+v", c)
	}
	// french headers too
	if c, ok := detectHeader([]string{"courriel", "prénom", "nom"}); !ok || c.email != 0 || c.first != 1 || c.last != 2 {
		t.Errorf("french header mapping = %+v (ok=%v)", c, ok)
	}
	// no email column → positional (not a header)
	if _, isHeader := detectHeader([]string{"a@b.com", "Foo", "Bar"}); isHeader {
		t.Error("a data row without an 'email' header cell is not a header")
	}
}

// buildXLSX writes a minimal valid .xlsx with one sheet + shared strings.
func buildXLSX(t *testing.T, shared []string, rows [][]int) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name, body string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	var sst bytes.Buffer
	sst.WriteString(`<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
	for _, s := range shared {
		sst.WriteString("<si><t>" + s + "</t></si>")
	}
	sst.WriteString(`</sst>`)
	add("xl/sharedStrings.xml", sst.String())

	var sheet bytes.Buffer
	sheet.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	cols := []string{"A", "B", "C", "D"}
	for ri, row := range rows {
		sheet.WriteString("<row>")
		for ci, idx := range row {
			ref := cols[ci] + strconv.Itoa(ri+1)
			sheet.WriteString(`<c r="` + ref + `" t="s"><v>` + strconv.Itoa(idx) + `</v></c>`)
		}
		sheet.WriteString("</row>")
	}
	sheet.WriteString(`</sheetData></worksheet>`)
	add("xl/worksheets/sheet1.xml", sheet.String())
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestParseXLSX(t *testing.T) {
	shared := []string{"email", "first name", "amira@example.com", "Amira", "karim@example.com", "Karim"}
	// header row (0,1), then two data rows
	data := buildXLSX(t, shared, [][]int{{0, 1}, {2, 3}, {4, 5}})
	rows, err := ParseSheet("members.xlsx", data)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("expected 3 rows, got %d: %v", len(rows), rows)
	}
	if rows[0][0] != "email" || rows[1][0] != "amira@example.com" || rows[1][1] != "Amira" {
		t.Errorf("parsed rows = %v", rows)
	}
	// .xls is refused with a friendly error
	if _, err := ParseSheet("old.xls", []byte("x")); err == nil {
		t.Error("legacy .xls should be refused")
	}
}
