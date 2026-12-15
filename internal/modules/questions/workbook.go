package questions

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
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
	maxQuestionWorkbookBytes    = 5 << 20
	maxQuestionWorkbookRows     = 500
	maxQuestionWorkbookExpanded = 24 << 20
)

var questionWorkbookHeaders = []string{
	"Pertanyaan", "Opsi A", "Opsi B", "Opsi C", "Opsi D", "Kunci (A-D)", "Bobot", "Pembahasan",
}

var questionWorkbookExampleRow = []any{
	"Berapakah hasil 2 + 3?", "4", "5", "", "", "B", 1, "2 + 3 = 5.",
}

type WorkbookIssue struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

type WorkbookPreviewRow struct {
	ExcelRow    int             `json:"excel_row"`
	Stem        string          `json:"question"`
	Options     []string        `json:"options"`
	AnswerKey   string          `json:"answer_key"`
	Points      float64         `json:"points"`
	Explanation string          `json:"explanation,omitempty"`
	Valid       bool            `json:"valid"`
	Issues      []WorkbookIssue `json:"issues"`
}

type WorkbookPreview struct {
	Total      int                  `json:"total"`
	Valid      int                  `json:"valid"`
	Invalid    int                  `json:"invalid"`
	Importable bool                 `json:"importable"`
	Rows       []WorkbookPreviewRow `json:"rows"`
}

func questionTemplateWorkbook() ([]byte, error) {
	file := excelize.NewFile()
	defer file.Close()
	if err := file.SetSheetName("Sheet1", "Panduan"); err != nil {
		return nil, err
	}
	guideRows := [][]any{
		{"Tujuan", "Template untuk soal pilihan ganda satu-jawaban di Bank Soal."},
		{"Data", "Isi satu soal pada setiap baris sheet Soal. Baris 4 adalah contoh format; contoh yang masih utuh diabaikan saat impor."},
		{"Pertanyaan", "Wajib diisi, teks maksimal 10.000 karakter."},
		{"Pilihan", "Isi sedikitnya dua opsi. Opsi harus berurutan mulai A; maksimal sampai D."},
		{"Kunci", "Isi huruf A, B, C, atau D yang menunjuk opsi terisi. Tepat satu kunci benar."},
		{"Bobot", "Wajib angka lebih dari 0 dan maksimal 1.000 poin. Gunakan format angka Excel."},
		{"Pembahasan", "Opsional, maksimal 5.000 karakter. Ditampilkan pada editor latihan setelah soal dipilih."},
		{"Contoh & aman", "Baris pertama pada sheet Soal berisi contoh fiktif. Ganti atau hapus sebelum impor. Preview tidak menyimpan; satu baris salah membatalkan seluruh impor. Maks. 500 soal/5 MiB. Macro, formula, dan external link ditolak."},
	}
	if err := xlsxstyle.WriteTableSheet(file, "Panduan", "Petunjuk singkat sebelum mengisi template impor soal.", []string{"Bagian", "Petunjuk"}, guideRows, []float64{24, 112}); err != nil {
		return nil, err
	}
	if err := xlsxstyle.WriteTableSheet(file, "Soal", "Satu baris untuk satu soal. Baris 4 adalah contoh format dan diabaikan jika masih utuh; ganti atau hapus sebelum impor.", questionWorkbookHeaders, [][]any{questionWorkbookExampleRow}, []float64{58, 32, 32, 32, 32, 17, 14, 54}); err != nil {
		return nil, err
	}
	buffer, err := file.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func parseQuestionWorkbook(data []byte) (WorkbookPreview, []Question, error) {
	file, err := openQuestionWorkbook(data)
	if err != nil {
		return WorkbookPreview{}, nil, err
	}
	defer file.Close()
	sheets := file.GetSheetList()
	hasQuestions := false
	for _, sheet := range sheets {
		if sheet == "Soal" {
			hasQuestions = true
			continue
		}
		if sheet != "Panduan" {
			return WorkbookPreview{}, nil, fmt.Errorf("sheet %q tidak dikenali; gunakan template impor soal LMS Citra Negara", sheet)
		}
	}
	if !hasQuestions {
		return WorkbookPreview{}, nil, fmt.Errorf("sheet Soal tidak ditemukan")
	}
	rows, err := file.GetRows("Soal", excelize.Options{RawCellValue: true})
	if err != nil || len(rows) < 3 {
		return WorkbookPreview{}, nil, fmt.Errorf("header sheet Soal tidak sesuai template")
	}
	if len(rows) > maxQuestionWorkbookRows+4 {
		return WorkbookPreview{}, nil, fmt.Errorf("maksimal %d baris data soal per workbook", maxQuestionWorkbookRows)
	}
	if len(rows[2]) != len(questionWorkbookHeaders) {
		return WorkbookPreview{}, nil, fmt.Errorf("header sheet Soal tidak sesuai template")
	}
	for column, expected := range questionWorkbookHeaders {
		if strings.TrimSpace(rows[2][column]) != expected {
			return WorkbookPreview{}, nil, fmt.Errorf("header kolom %d pada sheet Soal tidak sesuai template", column+1)
		}
	}
	for rowIndex, row := range rows {
		for column := range row {
			cell, _ := excelize.CoordinatesToCellName(column+1, rowIndex+1)
			formula, formulaErr := file.GetCellFormula("Soal", cell)
			if formulaErr != nil || formula != "" {
				return WorkbookPreview{}, nil, fmt.Errorf("Soal baris %d memuat formula; gunakan nilai biasa", rowIndex+1)
			}
		}
	}

	preview := WorkbookPreview{Rows: make([]WorkbookPreviewRow, 0, len(rows)-3)}
	questions := make([]Question, 0, len(rows)-3)
	seen := make(map[string]int)
	for index, row := range rows[3:] {
		if questionRowBlank(row) || isQuestionWorkbookExampleRow(row) {
			continue
		}
		rowNumber := index + 4
		preview.Total++
		if preview.Total > maxQuestionWorkbookRows {
			return WorkbookPreview{}, nil, fmt.Errorf("maksimal %d baris data soal per workbook", maxQuestionWorkbookRows)
		}
		item := WorkbookPreviewRow{
			ExcelRow:    rowNumber,
			Stem:        questionValue(row, 0),
			Options:     []string{questionValue(row, 1), questionValue(row, 2), questionValue(row, 3), questionValue(row, 4)},
			AnswerKey:   strings.ToUpper(questionValue(row, 5)),
			Explanation: questionValue(row, 7),
		}
		item.Valid = true
		addIssue := func(field, message string) {
			item.Valid = false
			item.Issues = append(item.Issues, WorkbookIssue{Field: field, Message: message})
		}
		for column := range row {
			if column >= len(questionWorkbookHeaders) {
				addIssue("header", "Ada nilai di luar kolom template.")
				break
			}
			cell, _ := excelize.CoordinatesToCellName(column+1, rowNumber)
			cellType, typeErr := file.GetCellType("Soal", cell)
			if typeErr != nil {
				addIssue(questionWorkbookHeaders[column], "Tipe sel tidak dapat dibaca.")
				continue
			}
			value := questionValue(row, column)
			if value == "" || cellType == excelize.CellTypeUnset {
				continue
			}
			if column == 6 {
				if cellType != excelize.CellTypeNumber {
					addIssue("Bobot", "Bobot harus berupa angka Excel.")
				}
			} else if cellType != excelize.CellTypeSharedString && cellType != excelize.CellTypeInlineString {
				addIssue(questionWorkbookHeaders[column], "Nilai harus berupa teks.")
			}
		}
		if item.Stem == "" {
			addIssue("Pertanyaan", "Pertanyaan wajib diisi.")
		} else if len([]rune(item.Stem)) > 10000 {
			addIssue("Pertanyaan", "Pertanyaan maksimal 10.000 karakter.")
		}
		for optionIndex, option := range item.Options {
			if len([]rune(option)) > 2000 {
				addIssue("Opsi "+string(rune('A'+optionIndex)), "Opsi maksimal 2.000 karakter.")
			}
		}
		if item.Options[0] == "" || item.Options[1] == "" {
			addIssue("Opsi A-D", "Sedikitnya opsi A dan B harus terisi.")
		}
		gap := false
		filledOptions := 0
		for _, option := range item.Options {
			if option == "" {
				gap = true
				continue
			}
			if gap {
				addIssue("Opsi A-D", "Isi opsi secara berurutan tanpa melewati huruf.")
				break
			}
			filledOptions++
		}
		if len(item.AnswerKey) != 1 || item.AnswerKey[0] < 'A' || item.AnswerKey[0] > 'D' {
			addIssue("Kunci (A-D)", "Kunci harus berupa satu huruf A, B, C, atau D.")
		} else if item.Options[item.AnswerKey[0]-'A'] == "" {
			addIssue("Kunci (A-D)", "Kunci harus menunjuk ke opsi yang terisi.")
		}
		weight, weightErr := strconv.ParseFloat(questionValue(row, 6), 64)
		if weightErr != nil || math.IsNaN(weight) || math.IsInf(weight, 0) || weight <= 0 || weight > 1000 {
			addIssue("Bobot", "Bobot harus lebih dari 0 dan maksimal 1.000.")
		} else {
			item.Points = weight
		}
		if len([]rune(item.Explanation)) > 5000 {
			addIssue("Pembahasan", "Pembahasan maksimal 5.000 karakter.")
		}
		if filledOptions < 2 {
			item.Valid = false
		}
		fingerprint := questionFingerprint(item.Stem, item.Options[:filledOptions])
		if fingerprint != "" {
			if firstRow, exists := seen[fingerprint]; exists {
				addIssue("Pertanyaan", fmt.Sprintf("Duplikat dengan soal pada baris %d.", firstRow))
			} else {
				seen[fingerprint] = rowNumber
			}
		}
		if item.Valid {
			preview.Valid++
			options := make([]OptionRequest, filledOptions)
			for optionIndex := 0; optionIndex < filledOptions; optionIndex++ {
				options[optionIndex] = OptionRequest{Content: item.Options[optionIndex], IsCorrect: int(item.AnswerKey[0]-'A') == optionIndex}
			}
			question := Question{Type: TypeSingleChoice, Stem: item.Stem, Explanation: item.Explanation, DefaultPoints: item.Points, Status: "active", Version: 1}
			question.Options = buildOptions(question.ID, options)
			questions = append(questions, question)
		} else {
			preview.Invalid++
		}
		preview.Rows = append(preview.Rows, item)
	}
	if preview.Total == 0 {
		return WorkbookPreview{}, nil, fmt.Errorf("sheet Soal belum berisi baris soal")
	}
	preview.Importable = preview.Invalid == 0 && preview.Total > 0
	return preview, questions, nil
}

func openQuestionWorkbook(data []byte) (*excelize.File, error) {
	if len(data) == 0 || len(data) > maxQuestionWorkbookBytes {
		return nil, fmt.Errorf("ukuran workbook harus maksimal 5 MiB")
	}
	if err := validateQuestionXLSXArchive(data); err != nil {
		return nil, err
	}
	file, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{RawCellValue: true, UnzipSizeLimit: maxQuestionWorkbookExpanded, UnzipXMLSizeLimit: maxQuestionWorkbookExpanded})
	if err != nil {
		return nil, fmt.Errorf("file bukan workbook XLSX yang aman dan dapat dibaca")
	}
	return file, nil
}

func validateQuestionXLSXArchive(data []byte) error {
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
		if entry.UncompressedSize64 > maxQuestionWorkbookExpanded-expanded {
			return fmt.Errorf("ukuran data di dalam XLSX melebihi 24 MiB")
		}
		expanded += entry.UncompressedSize64
		lowerName := strings.ToLower(name)
		if strings.Contains(lowerName, "vbaproject") || strings.HasSuffix(lowerName, ".xlsm") || strings.HasPrefix(lowerName, "xl/externallinks/") {
			return fmt.Errorf("macro dan external link tidak didukung")
		}
		if name == "[Content_Types].xml" {
			contentTypesFound = true
			if entry.UncompressedSize64 > 1<<20 {
				return fmt.Errorf("metadata XLSX terlalu besar")
			}
			reader, openErr := entry.Open()
			if openErr != nil {
				return fmt.Errorf("metadata XLSX tidak dapat dibaca")
			}
			contentTypes, readErr := io.ReadAll(io.LimitReader(reader, (1<<20)+1))
			closeErr := reader.Close()
			if readErr != nil || closeErr != nil || len(contentTypes) > 1<<20 || strings.Contains(strings.ToLower(string(contentTypes)), "macroenabled") {
				return fmt.Errorf("workbook dengan macro tidak didukung")
			}
		}
		if name == "xl/workbook.xml" {
			workbookFound = true
		}
		if strings.HasPrefix(name, "xl/worksheets/sheet") && strings.HasSuffix(name, ".xml") {
			sheetFound = true
			reader, openErr := entry.Open()
			if openErr != nil {
				return fmt.Errorf("sheet XLSX tidak dapat dibaca")
			}
			sheetXML, readErr := io.ReadAll(io.LimitReader(reader, int64(maxQuestionWorkbookExpanded)+1))
			closeErr := reader.Close()
			if readErr != nil || closeErr != nil || uint64(len(sheetXML)) != entry.UncompressedSize64 {
				return fmt.Errorf("sheet XLSX tidak dapat dibaca")
			}
			hasFormula, formulaErr := hasFormulaElement(sheetXML)
			if formulaErr != nil {
				return fmt.Errorf("sheet XLSX tidak valid")
			}
			if hasFormula {
				return fmt.Errorf("workbook memuat formula; gunakan nilai biasa")
			}
		}
		if strings.HasSuffix(lowerName, ".rels") {
			if entry.UncompressedSize64 > 1<<20 {
				return fmt.Errorf("relasi XLSX terlalu besar")
			}
			reader, openErr := entry.Open()
			if openErr != nil {
				return fmt.Errorf("relasi XLSX tidak dapat dibaca")
			}
			relationships, readErr := io.ReadAll(io.LimitReader(reader, (1<<20)+1))
			closeErr := reader.Close()
			if readErr != nil || closeErr != nil || len(relationships) > 1<<20 {
				return fmt.Errorf("relasi XLSX tidak dapat dibaca")
			}
			external, parseErr := hasExternalRelationship(relationships)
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

func hasFormulaElement(data []byte) (bool, error) {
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

func hasExternalRelationship(data []byte) (bool, error) {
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

func questionRowBlank(row []string) bool {
	for _, value := range row {
		if strings.TrimSpace(value) != "" {
			return false
		}
	}
	return true
}

func questionValue(row []string, index int) string {
	if index >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[index])
}

func isQuestionWorkbookExampleRow(row []string) bool {
	for index, expected := range questionWorkbookExampleRow {
		if questionValue(row, index) != fmt.Sprint(expected) {
			return false
		}
	}
	for index := len(questionWorkbookExampleRow); index < len(row); index++ {
		if strings.TrimSpace(row[index]) != "" {
			return false
		}
	}
	return true
}

func questionFingerprint(stem string, options []string) string {
	stem = normalizeQuestionText(stem)
	if stem == "" || len(options) < 2 {
		return ""
	}
	parts := make([]string, 0, len(options)+1)
	parts = append(parts, stem)
	for _, option := range options {
		parts = append(parts, normalizeQuestionText(option))
	}
	return strings.Join(parts, "\x00")
}

func normalizeQuestionText(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(value)), " "))
}

func workbookDigest(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func updatePreviewCounts(preview *WorkbookPreview) {
	preview.Valid = 0
	preview.Invalid = 0
	for _, row := range preview.Rows {
		if row.Valid {
			preview.Valid++
		} else {
			preview.Invalid++
		}
	}
	preview.Importable = preview.Total > 0 && preview.Invalid == 0
}
