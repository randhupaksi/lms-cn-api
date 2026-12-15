package academics

import (
	"net/http"

	"lms-cn-api/internal/authz"
	"lms-cn-api/internal/xlsxstyle"
	"lms-cn-api/pkg/apperror"

	"github.com/xuri/excelize/v2"
)

const structureTemplateLastRow = "1003"

func (s *Service) StructureWorkbookTemplate(actor authz.Principal) ([]byte, error) {
	if err := requireAcademicManager(actor); err != nil {
		return nil, err
	}
	data, err := academicStructureTemplateWorkbook()
	if err != nil {
		return nil, apperror.Wrap(http.StatusInternalServerError, "ACADEMIC_WORKBOOK_TEMPLATE_FAILED", "Template struktur akademik belum dapat dibuat", err)
	}
	return data, nil
}

func academicStructureTemplateWorkbook() ([]byte, error) {
	file := excelize.NewFile()
	defer file.Close()
	if err := file.SetSheetName("Sheet1", "Jurusan"); err != nil {
		return nil, err
	}

	sheets := []struct {
		name    string
		note    string
		headers []string
		widths  []float64
	}{
		{
			name:    "Jurusan",
			note:    "Cakupan master Jurusan. Kode menjadi acuan relasi Kelas dan harus unik.",
			headers: []string{"Kode Jurusan", "Nama Jurusan", "Status (Aktif/Nonaktif)"},
			widths:  []float64{20, 56, 24},
		},
		{
			name:    "Kelas",
			note:    "Isi tahun ajaran, tingkat 1–12, kode jurusan dari sheet Jurusan, dan nomor rombel positif. Nama kelas diturunkan otomatis di LMS; jangan isi nama atau ID manual.",
			headers: []string{"Tahun Ajaran", "Tingkat (1–12)", "Kode Jurusan", "Nomor Rombel"},
			widths:  []float64{24, 20, 20, 18},
		},
		{
			name:    "Mata Pelajaran",
			note:    "Cakupan master Mata Pelajaran. Kode dan nama digunakan saat course disusun.",
			headers: []string{"Kode Mata Pelajaran", "Nama Mata Pelajaran", "Status (Aktif/Nonaktif)"},
			widths:  []float64{24, 48, 24},
		},
	}

	for index, sheet := range sheets {
		if index > 0 {
			if _, err := file.NewSheet(sheet.name); err != nil {
				return nil, err
			}
		}
		if err := xlsxstyle.WriteTableSheet(file, sheet.name, sheet.note, sheet.headers, nil, sheet.widths); err != nil {
			return nil, err
		}
	}
	if err := addStructureTemplateDropdown(file, "Jurusan", "C", "Pilih status", []string{"Aktif", "Nonaktif"}); err != nil {
		return nil, err
	}
	if err := addStructureTemplateDropdown(file, "Mata Pelajaran", "C", "Pilih status", []string{"Aktif", "Nonaktif"}); err != nil {
		return nil, err
	}
	if err := addStructureTemplateDropdown(file, "Kelas", "B", "Pilih tingkat", []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12"}); err != nil {
		return nil, err
	}
	file.SetActiveSheet(0)
	buffer, err := file.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func addStructureTemplateDropdown(file *excelize.File, sheet, column, prompt string, values []string) error {
	validation := excelize.NewDataValidation(true)
	validation.Sqref = column + "4:" + column + structureTemplateLastRow
	validation.SetInput(prompt, "Pilih nilai dari daftar yang tersedia.")
	validation.SetError(excelize.DataValidationErrorStyleStop, "Nilai tidak valid", "Pilih nilai dari daftar.")
	if err := validation.SetDropList(values); err != nil {
		return err
	}
	return file.AddDataValidation(sheet, validation)
}
