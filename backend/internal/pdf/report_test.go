package pdf

import (
	"bytes"
	"testing"
	"time"
)

func TestReportIncludesLogoAndIsValidPDF(t *testing.T) {
	out, err := Render(ReportData{CompanyName: "Jaybus", Tagline: "Project Delivery", BrandColor: "#1d4ed8", Title: "Progress Report",
		PeriodStart: "1 Jan 2026", PeriodEnd: "31 Jan 2026", GeneratedAt: time.Now(), GeneratedBy: "Test", ProjectName: "Pump Station", Reference: "PRJ-1"})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(out, []byte("%PDF-")) {
		t.Fatal("not a PDF")
	}
	if !bytes.Contains(out, []byte("/Subtype /Image")) {
		t.Fatal("the company logo should be embedded in the report header")
	}
	if len(logoJPG) < 1000 {
		t.Fatal("embedded logo is missing")
	}
}
