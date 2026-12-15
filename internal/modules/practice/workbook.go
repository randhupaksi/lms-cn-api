package practice

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"path"
	"strconv"
	"strings"

	"lms-cn-api/internal/xlsxstyle"

	"github.com/xuri/excelize/v2"
)

const (
	maxPracticeWorkbookBytes    = 5 << 20
	maxPracticeWorkbookExpanded = 24 << 20
	maxPracticeWorkbookRows     = 50
)

var practiceWorkbookHeaders = []string{
	"Pertanyaan", "Opsi A", "Opsi B", "Opsi C", "Opsi D", "Opsi E", "Opsi F",
	"Kunci (A-F)", "Poin", "Pembahasan",
}

var practiceWorkbookExampleRow = []any{
	"Berapakah hasil 2 + 3?", "4", "5", "", "", "", "", "B", 1, "2 + 3 = 5.",
}

type PracticeWorkbookIssue struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

type PracticeWorkbookRow struct {
	ExcelRow    int                     `json:"excel_row"`
	Prompt      string                  `json:"prompt"`
	Options     []string                `json:"options"`
	AnswerKey   string                  `json:"answer_key"`
	Points      float64                 `json:"points"`
	Explanation string                  `json:"explanation"`
	Valid       bool                    `json:"valid"`
	Issues      []PracticeWorkbookIssue `json:"issues"`
}

type PracticeWorkbookPreview struct {
	Total      int                   `json:"total"`
	Valid      int                   `json:"valid"`
	Invalid    int                   `json:"invalid"`
	Importable bool                  `json:"importable"`
	Rows       []PracticeWorkbookRow `json:"rows"`
}

func practiceWorkbookTemplate() ([]byte, error) {
	file := excelize.NewFile()
	defer file.Close()
	if err := file.SetSheetName("Sheet1", "Soal"); err != nil {
		return nil, err
	}
	widths := []float64{58, 26, 26, 26, 26, 26, 26, 18, 12, 54}
	if err := xlsxstyle.WriteTableSheet(
		file,
		"Soal",
		"Satu baris untuk satu soal Kuis Latihan. Baris 4 adalah contoh format dan diabaikan jika masih utuh; ganti atau hapus sebelum impor. Isi opsi 2–6 secara berurutan; pilih kunci A–F. Poin harus berupa angka Excel.",
		practiceWorkbookHeaders,
		[][]any{practiceWorkbookExampleRow},
		widths,
	); err != nil {
		return nil, err
	}
	buffer, err := file.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func parsePracticeWorkbook(data []byte) (PracticeWorkbookPreview, error) {
	file, err := openPracticeWorkbook(data)
	if err != nil {
		return PracticeWorkbookPreview{}, err
	}
	defer file.Close()
	sheets := file.GetSheetList()
	if len(sheets) != 1 || sheets[0] != "Soal" {
		return PracticeWorkbookPreview{}, fmt.Errorf("gunakan satu sheet bernama Soal; sheet panduan dan sheet tambahan tidak didukung")
	}
	rows, err := file.GetRows("Soal", excelize.Options{RawCellValue: true})
	if err != nil || len(rows) < 3 {
		return PracticeWorkbookPreview{}, fmt.Errorf("header sheet Soal tidak sesuai template")
	}
	if len(rows) > maxPracticeWorkbookRows+4 {
		return PracticeWorkbookPreview{}, fmt.Errorf("maksimal %d baris soal per workbook", maxPracticeWorkbookRows)
	}
	if len(rows[2]) != len(practiceWorkbookHeaders) {
		return PracticeWorkbookPreview{}, fmt.Errorf("jumlah kolom sheet Soal tidak sesuai template")
	}
	for column, expected := range practiceWorkbookHeaders {
		if strings.TrimSpace(rows[2][column]) != expected {
			return PracticeWorkbookPreview{}, fmt.Errorf("header kolom %d pada sheet Soal tidak sesuai template", column+1)
		}
	}

	preview := PracticeWorkbookPreview{Rows: make([]PracticeWorkbookRow, 0, len(rows)-3)}
	seen := make(map[string]int)
	for index, row := range rows[3:] {
		if practiceWorkbookRowBlank(row) || isPracticeWorkbookExampleRow(row) {
			continue
		}
		rowNumber := index + 4
		preview.Total++
		if preview.Total > maxPracticeWorkbookRows {
			return PracticeWorkbookPreview{}, fmt.Errorf("maksimal %d baris soal per workbook", maxPracticeWorkbookRows)
		}
		item := PracticeWorkbookRow{
			ExcelRow:    rowNumber,
			Prompt:      practiceWorkbookValue(row, 0),
			Options:     make([]string, 6),
			AnswerKey:   strings.ToUpper(practiceWorkbookValue(row, 7)),
			Explanation: practiceWorkbookValue(row, 9),
			Valid:       true,
			Issues:      []PracticeWorkbookIssue{},
		}
		for optionIndex := range item.Options {
			item.Options[optionIndex] = practiceWorkbookValue(row, optionIndex+1)
		}
		addIssue := func(field, message string) {
			item.Valid = false
			item.Issues = append(item.Issues, PracticeWorkbookIssue{Field: field, Message: message})
		}
		for column := range row {
			if column >= len(practiceWorkbookHeaders) {
				addIssue("Kolom", "Ada nilai di luar kolom template.")
				break
			}
			cell, _ := excelize.CoordinatesToCellName(column+1, rowNumber)
			cellType, typeErr := file.GetCellType("Soal", cell)
			if typeErr != nil {
				addIssue(practiceWorkbookHeaders[column], "Tipe sel tidak dapat dibaca.")
				continue
			}
			value := practiceWorkbookValue(row, column)
			if value == "" || cellType == excelize.CellTypeUnset {
				continue
			}
			if column == 8 {
				if cellType != excelize.CellTypeNumber {
					addIssue("Poin", "Poin harus berupa angka Excel.")
				}
			} else if cellType != excelize.CellTypeSharedString && cellType != excelize.CellTypeInlineString {
				addIssue(practiceWorkbookHeaders[column], "Nilai harus berupa teks.")
			}
		}

		if item.Prompt == "" {
			addIssue("Pertanyaan", "Pertanyaan wajib diisi.")
		} else if len([]rune(item.Prompt)) > 10000 {
			addIssue("Pertanyaan", "Pertanyaan maksimal 10.000 karakter.")
		}
		for optionIndex, option := range item.Options {
			if len([]rune(option)) > 2000 {
				addIssue("Opsi "+string(rune('A'+optionIndex)), "Opsi maksimal 2.000 karakter.")
			}
		}
		if item.Options[0] == "" || item.Options[1] == "" {
			addIssue("Opsi A-F", "Sedikitnya opsi A dan B harus terisi.")
		}
		gap := false
		filledOptions := 0
		for _, option := range item.Options {
			if option == "" {
				gap = true
				continue
			}
			if gap {
				addIssue("Opsi A-F", "Isi opsi secara berurutan tanpa melewati huruf.")
				break
			}
			filledOptions++
		}
		if len(item.AnswerKey) != 1 || item.AnswerKey[0] < 'A' || item.AnswerKey[0] > 'F' {
			addIssue("Kunci (A-F)", "Kunci harus berupa satu huruf A sampai F.")
		} else if item.Options[item.AnswerKey[0]-'A'] == "" {
			addIssue("Kunci (A-F)", "Kunci harus menunjuk ke opsi yang terisi.")
		}
		points, pointsErr := strconv.ParseFloat(practiceWorkbookValue(row, 8), 64)
		if pointsErr != nil || math.IsNaN(points) || math.IsInf(points, 0) || points <= 0 || points > 1000 {
			addIssue("Poin", "Poin harus lebih dari 0 dan maksimal 1.000.")
		} else {
			item.Points = points
		}
		if len([]rune(item.Explanation)) > 5000 {
			addIssue("Pembahasan", "Pembahasan maksimal 5.000 karakter.")
		}
		if filledOptions < 2 {
			item.Valid = false
		}
		fingerprint := practiceQuestionFingerprint(item.Prompt, item.Options[:filledOptions])
		if item.Valid && fingerprint != "" {
			if firstRow, exists := seen[fingerprint]; exists {
				addIssue("Pertanyaan", fmt.Sprintf("Duplikat dengan soal pada baris %d.", firstRow))
			} else {
				seen[fingerprint] = rowNumber
			}
		}
		if item.Valid {
			preview.Valid++
		} else {
			preview.Invalid++
		}
		preview.Rows = append(preview.Rows, item)
	}
	if preview.Total == 0 {
		return PracticeWorkbookPreview{}, fmt.Errorf("sheet Soal belum berisi baris soal")
	}
	preview.Importable = preview.Valid > 0
	return preview, nil
}

func openPracticeWorkbook(data []byte) (*excelize.File, error) {
	if len(data) == 0 || len(data) > maxPracticeWorkbookBytes {
		return nil, fmt.Errorf("ukuran file harus maksimal 5 MiB")
	}
	if err := validatePracticeXLSXArchive(data); err != nil {
		return nil, err
	}
	file, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{
		RawCellValue: true, UnzipSizeLimit: maxPracticeWorkbookExpanded, UnzipXMLSizeLimit: maxPracticeWorkbookExpanded,
	})
	if err != nil {
		return nil, fmt.Errorf("file bukan workbook XLSX yang aman dan dapat dibaca")
	}
	return file, nil
}

func validatePracticeXLSXArchive(data []byte) error {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(archive.File) > 4096 {
		return fmt.Errorf("arsip XLSX tidak valid")
	}
	var expanded uint64
	contentTypesFound, workbookFound, sheetFound := false, false, false
	for _, entry := range archive.File {
		name := strings.ReplaceAll(entry.Name, "\\", "/")
		cleanName := path.Clean(name)
		if strings.HasPrefix(name, "/") || cleanName == ".." || strings.HasPrefix(cleanName, "../") {
			return fmt.Errorf("arsip XLSX memiliki path yang tidak valid")
		}
		if entry.UncompressedSize64 > maxPracticeWorkbookExpanded-expanded {
			return fmt.Errorf("ukuran data di dalam XLSX melebihi 24 MiB")
		}
		expanded += entry.UncompressedSize64
		lowerName := strings.ToLower(name)
		if strings.Contains(lowerName, "vbaproject") || strings.HasSuffix(lowerName, ".xlsm") || strings.HasPrefix(lowerName, "xl/externallinks/") {
			return fmt.Errorf("macro dan external link tidak didukung")
		}
		if name == "[Content_Types].xml" {
			contentTypesFound = true
			contentTypes, readErr := readPracticeZIPEntry(entry, 1<<20)
			if readErr != nil || strings.Contains(strings.ToLower(string(contentTypes)), "macroenabled") {
				return fmt.Errorf("workbook dengan macro tidak didukung")
			}
		}
		if name == "xl/workbook.xml" {
			workbookFound = true
		}
		if strings.HasPrefix(name, "xl/worksheets/sheet") && strings.HasSuffix(name, ".xml") {
			sheetFound = true
			sheetXML, readErr := readPracticeZIPEntry(entry, maxPracticeWorkbookExpanded)
			if readErr != nil {
				return fmt.Errorf("sheet XLSX tidak dapat dibaca")
			}
			hasFormula, formulaErr := practiceHasFormula(sheetXML)
			if formulaErr != nil {
				return fmt.Errorf("sheet XLSX tidak valid")
			}
			if hasFormula {
				return fmt.Errorf("workbook memuat formula; gunakan nilai biasa")
			}
		}
		if strings.HasSuffix(lowerName, ".rels") {
			relationships, readErr := readPracticeZIPEntry(entry, 1<<20)
			if readErr != nil {
				return fmt.Errorf("relasi XLSX tidak dapat dibaca")
			}
			external, parseErr := practiceHasExternalRelationship(relationships)
			if parseErr != nil {
				return fmt.Errorf("relasi XLSX tidak valid")
			}
			if external {
				return fmt.Errorf("external link tidak didukung")
			}
		}
	}
	if !contentTypesFound || !workbookFound || !sheetFound {
		return fmt.Errorf("struktur workbook XLSX tidak lengkap")
	}
	return nil
}

func readPracticeZIPEntry(entry *zip.File, limit uint64) ([]byte, error) {
	if entry.UncompressedSize64 > limit {
		return nil, fmt.Errorf("entry XLSX terlalu besar")
	}
	reader, err := entry.Open()
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	data, err := io.ReadAll(io.LimitReader(reader, int64(limit)+1))
	if err != nil || uint64(len(data)) > limit || uint64(len(data)) != entry.UncompressedSize64 {
		return nil, fmt.Errorf("entry XLSX tidak dapat dibaca")
	}
	return data, nil
}

func practiceHasFormula(data []byte) (bool, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	for {
		token, err := decoder.Token()
		if err != nil {
			if err == io.EOF {
				return false, nil
			}
			return false, err
		}
		start, ok := token.(xml.StartElement)
		if ok && strings.EqualFold(start.Name.Local, "f") {
			return true, nil
		}
	}
}

func practiceHasExternalRelationship(data []byte) (bool, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	for {
		token, err := decoder.Token()
		if err != nil {
			if err == io.EOF {
				return false, nil
			}
			return false, err
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		for _, attribute := range start.Attr {
			if strings.EqualFold(attribute.Name.Local, "TargetMode") && strings.EqualFold(attribute.Value, "External") {
				return true, nil
			}
		}
	}
}

func practiceWorkbookRowBlank(row []string) bool {
	for _, value := range row {
		if strings.TrimSpace(value) != "" {
			return false
		}
	}
	return true
}

func practiceWorkbookValue(row []string, index int) string {
	if index >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[index])
}

func isPracticeWorkbookExampleRow(row []string) bool {
	for index, expected := range practiceWorkbookExampleRow {
		if practiceWorkbookValue(row, index) != fmt.Sprint(expected) {
			return false
		}
	}
	for index := len(practiceWorkbookExampleRow); index < len(row); index++ {
		if strings.TrimSpace(row[index]) != "" {
			return false
		}
	}
	return true
}

func practiceQuestionFingerprint(prompt string, options []string) string {
	prompt = strings.ToLower(strings.Join(strings.Fields(prompt), " "))
	if prompt == "" || len(options) < 2 {
		return ""
	}
	parts := make([]string, 0, len(options)+1)
	parts = append(parts, prompt)
	for _, option := range options {
		parts = append(parts, strings.ToLower(strings.Join(strings.Fields(option), " ")))
	}
	return strings.Join(parts, "\x00")
}
