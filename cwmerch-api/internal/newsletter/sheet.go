package newsletter

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// MaxImportBytes caps an uploaded subscriber-list file.
const MaxImportBytes = 8 << 20

// ParseSheet turns an uploaded subscriber-list file (CSV or XLSX) into rows of
// cell strings. The caller feeds the rows to ImportRows. Stdlib only: CSV via
// encoding/csv, XLSX via archive/zip + encoding/xml (no third-party dependency).
// Legacy binary .xls is not supported — ask for CSV or XLSX.
func ParseSheet(filename string, data []byte) ([][]string, error) {
	name := strings.ToLower(strings.TrimSpace(filename))
	switch {
	case strings.HasSuffix(name, ".xlsx"):
		return parseXLSX(data)
	case strings.HasSuffix(name, ".xls"):
		return nil, refuse(http.StatusBadRequest, "errors.importXls", "The old .xls format isn't supported — export the file as .csv or .xlsx")
	default:
		// .csv, .tsv, .txt, or an unknown extension: treat as delimited text.
		return parseCSV(data), nil
	}
}

// parseCSV reads comma- or semicolon-separated text (variable column count).
func parseCSV(data []byte) [][]string {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	comma := ','
	// Pick the delimiter that occurs more on the first non-empty line.
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if strings.Count(line, ";") > strings.Count(line, ",") {
			comma = ';'
		}
		break
	}
	r := csv.NewReader(strings.NewReader(text))
	r.Comma = comma
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	r.TrimLeadingSpace = true
	out := [][]string{}
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			// Fall back to skipping a malformed line rather than failing the whole import.
			continue
		}
		out = append(out, rec)
	}
	return out
}

// --- minimal XLSX reader ---

type xlsxSST struct {
	Items []xlsxSI `xml:"si"`
}
type xlsxSI struct {
	T string    `xml:"t"`
	R []xlsxRun `xml:"r"`
}
type xlsxRun struct {
	T string `xml:"t"`
}

func (si xlsxSI) text() string {
	if len(si.R) == 0 {
		return si.T
	}
	var b strings.Builder
	for _, r := range si.R {
		b.WriteString(r.T)
	}
	return b.String()
}

type xlsxSheet struct {
	Rows []struct {
		Cells []struct {
			R  string `xml:"r,attr"`
			T  string `xml:"t,attr"`
			V  string `xml:"v"`
			Is struct {
				T string    `xml:"t"`
				R []xlsxRun `xml:"r"`
			} `xml:"is"`
		} `xml:"c"`
	} `xml:"sheetData>row"`
}

func parseXLSX(data []byte) ([][]string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, refuse(http.StatusBadRequest, "errors.importInvalid", "The file could not be read as an .xlsx")
	}
	files := map[string]*zip.File{}
	sheetName := ""
	for _, f := range zr.File {
		files[f.Name] = f
		if strings.HasPrefix(f.Name, "xl/worksheets/sheet") && strings.HasSuffix(f.Name, ".xml") {
			if sheetName == "" || f.Name < sheetName {
				sheetName = f.Name // the lowest-numbered worksheet
			}
		}
	}
	if sheetName == "" {
		return nil, refuse(http.StatusBadRequest, "errors.importInvalid", "The .xlsx has no worksheet")
	}

	var shared []string
	if f := files["xl/sharedStrings.xml"]; f != nil {
		if raw, err := readZip(f); err == nil {
			var sst xlsxSST
			if xml.Unmarshal(raw, &sst) == nil {
				shared = make([]string, len(sst.Items))
				for i, si := range sst.Items {
					shared[i] = si.text()
				}
			}
		}
	}

	raw, err := readZip(files[sheetName])
	if err != nil {
		return nil, refuse(http.StatusBadRequest, "errors.importInvalid", "The worksheet could not be read")
	}
	var sheet xlsxSheet
	if err := xml.Unmarshal(raw, &sheet); err != nil {
		return nil, refuse(http.StatusBadRequest, "errors.importInvalid", "The worksheet could not be parsed")
	}

	out := make([][]string, 0, len(sheet.Rows))
	for _, row := range sheet.Rows {
		cells := map[int]string{}
		maxCol := -1
		for _, c := range row.Cells {
			col := colIndex(c.R)
			if col < 0 {
				continue
			}
			var val string
			switch c.T {
			case "s": // shared string: V is the index
				if idx, err := strconv.Atoi(strings.TrimSpace(c.V)); err == nil && idx >= 0 && idx < len(shared) {
					val = shared[idx]
				}
			case "inlineStr":
				val = c.Is.T
				for _, r := range c.Is.R {
					val += r.T
				}
			default: // "str" (formula) or a number/bool/date serial — keep the raw value
				val = c.V
			}
			cells[col] = val
			if col > maxCol {
				maxCol = col
			}
		}
		rec := make([]string, maxCol+1)
		for i := 0; i <= maxCol; i++ {
			rec[i] = cells[i]
		}
		out = append(out, rec)
	}
	return out, nil
}

func readZip(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, 64<<20))
}

// colIndex turns a cell reference ("B7", "AA3") into a 0-based column index; -1 if none.
func colIndex(ref string) int {
	col := -1
	for _, ch := range ref {
		c := ch
		if c >= 'a' && c <= 'z' {
			c -= 32
		}
		if c < 'A' || c > 'Z' {
			break
		}
		if col < 0 {
			col = 0
		}
		col = col*26 + int(c-'A'+1)
	}
	if col <= 0 {
		return -1
	}
	return col - 1
}
