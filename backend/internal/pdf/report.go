// Package pdf renders professional project progress reports from real project data.
package pdf

import (
	"bytes"
	_ "embed"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"strconv"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"
)

// logoJPG is the company logo shown in the report header.
//
//go:embed assets/logo.jpg
var logoJPG []byte

type Phase struct {
	Name     string
	Weight   float64
	Progress float64
}

type Milestone struct {
	Title      string
	TargetDate string
	ActualDate string
	Status     string
}

type Activity struct {
	Title    string
	Phase    string
	Date     string
	Progress int
	Overdue  bool
}

type Challenge struct {
	Period     string
	Challenges string
	Corrective string
}

type Photo struct {
	Caption string
	Data    []byte
	Type    string // JPG | PNG
}

type Budget struct {
	Currency                     string
	Approved, Spent, Remaining   float64
	Utilization                  float64
}

type ReportData struct {
	CompanyName, Tagline, BrandColor string
	Title                            string
	PeriodStart, PeriodEnd           string
	GeneratedAt                      time.Time
	GeneratedBy                      string

	ProjectName, Reference, Status, Priority, Location, Description string
	StartDate, PlannedEnd, ForecastEnd, ActualEnd                   string
	BaselineEnd                                                     string

	ClientName, ClientContact, ClientEmail string

	PublishedProgress, PlannedProgress, CalculatedProgress, Adjustment float64

	Phases      []Phase
	Milestones  []Milestone
	Completed   []Activity
	Outstanding []Activity
	Challenges  []Challenge
	Photos      []Photo
	Budget      *Budget
}

func hexRGB(h string) (int, int, int) {
	h = strings.TrimPrefix(h, "#")
	if len(h) != 6 {
		return 29, 78, 216
	}
	v, err := strconv.ParseUint(h, 16, 32)
	if err != nil {
		return 29, 78, 216
	}
	return int(v >> 16 & 0xff), int(v >> 8 & 0xff), int(v & 0xff)
}

func humanStatus(s string) string {
	s = strings.ReplaceAll(strings.ToLower(s), "_", " ")
	if s == "" {
		return "-"
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

// Render produces the PDF bytes.
func Render(d ReportData) ([]byte, error) {
	pdf := fpdf.New("P", "mm", "A4", "")
	tr := pdf.UnicodeTranslatorFromDescriptor("") // UTF-8 → cp1252 for core fonts
	br, bg, bb := hexRGB(d.BrandColor)
	const margin = 15.0
	pageW, _ := pdf.GetPageSize()
	contentW := pageW - 2*margin
	pdf.SetMargins(margin, 28, margin)
	pdf.SetAutoPageBreak(true, 18)

	logoOpt := fpdf.ImageOptions{ImageType: "JPG", ReadDpi: false}
	logoOK := registerSafely(pdf, "logo", logoOpt, logoJPG) != nil && pdf.Ok()

	pdf.SetHeaderFunc(func() {
		pdf.SetFillColor(br, bg, bb)
		pdf.Rect(0, 0, pageW, 18, "F")
		nameX := margin
		if logoOK {
			// The logo has a white background, so it sits on a small white tile on the coloured band.
			pdf.SetFillColor(255, 255, 255)
			pdf.RoundedRect(margin, 2, 14.5, 14, 1.5, "1234", "F")
			pdf.ImageOptions("logo", margin+0.6, 2.4, 13.3, 13.2, false, logoOpt, 0, "")
			nameX = margin + 17
		}
		pdf.SetTextColor(255, 255, 255)
		pdf.SetFont("Helvetica", "B", 13)
		pdf.SetXY(nameX, 5)
		pdf.CellFormat(contentW/2, 8, tr(d.CompanyName), "", 0, "L", false, 0, "")
		pdf.SetFont("Helvetica", "", 9)
		pdf.SetXY(margin+contentW/2, 5)
		pdf.CellFormat(contentW/2, 8, tr(d.Tagline), "", 0, "R", false, 0, "")
		pdf.SetTextColor(30, 41, 59)
		pdf.SetY(26)
	})
	pdf.SetFooterFunc(func() {
		pdf.SetY(-12)
		pdf.SetFont("Helvetica", "", 8)
		pdf.SetTextColor(100, 116, 139)
		pdf.CellFormat(contentW/2, 5, tr(fmt.Sprintf("%s · %s · Generated %s", d.Reference, d.ProjectName, d.GeneratedAt.UTC().Format("2 Jan 2006 15:04 UTC"))), "", 0, "L", false, 0, "")
		pdf.CellFormat(contentW/2, 5, fmt.Sprintf("Page %d of {nb}", pdf.PageNo()), "", 0, "R", false, 0, "")
	})
	pdf.AliasNbPages("{nb}")
	pdf.AddPage()

	// Title block
	pdf.SetFont("Helvetica", "B", 18)
	pdf.MultiCell(contentW, 8, tr(d.Title), "", "L", false)
	pdf.SetFont("Helvetica", "", 10)
	pdf.SetTextColor(71, 85, 105)
	pdf.CellFormat(contentW, 6, tr(fmt.Sprintf("Reporting period: %s to %s", d.PeriodStart, d.PeriodEnd)), "", 1, "L", false, 0, "")
	pdf.Ln(3)

	section := func(title string) {
		if pdf.GetY() > 255 {
			pdf.AddPage()
		}
		pdf.Ln(3)
		pdf.SetFont("Helvetica", "B", 12)
		pdf.SetTextColor(br, bg, bb)
		pdf.CellFormat(contentW, 7, tr(title), "", 1, "L", false, 0, "")
		pdf.SetDrawColor(br, bg, bb)
		pdf.SetLineWidth(0.4)
		pdf.Line(margin, pdf.GetY(), margin+contentW, pdf.GetY())
		pdf.Ln(2)
		pdf.SetTextColor(30, 41, 59)
	}

	kv := func(rows [][2]string) {
		colW := contentW / 2
		for i := 0; i < len(rows); i += 2 {
			for j := 0; j < 2 && i+j < len(rows); j++ {
				pdf.SetFont("Helvetica", "", 8)
				pdf.SetTextColor(100, 116, 139)
				x, y := pdf.GetXY()
				pdf.CellFormat(colW, 4, tr(strings.ToUpper(rows[i+j][0])), "", 2, "L", false, 0, "")
				pdf.SetFont("Helvetica", "B", 10)
				pdf.SetTextColor(30, 41, 59)
				pdf.CellFormat(colW, 5.5, tr(orDash(rows[i+j][1])), "", 0, "L", false, 0, "")
				pdf.SetXY(x+colW, y)
			}
			pdf.Ln(11)
			pdf.SetX(margin)
		}
	}

	section("Project details")
	kv([][2]string{
		{"Project", d.ProjectName}, {"Reference", d.Reference},
		{"Client", d.ClientName}, {"Client contact", strings.TrimSpace(d.ClientContact + " " + d.ClientEmail)},
		{"Status", humanStatus(d.Status)}, {"Location", d.Location},
		{"Start date", d.StartDate}, {"Planned completion", d.PlannedEnd},
		{"Forecast completion", d.ForecastEnd}, {"Actual completion", d.ActualEnd},
	})
	if strings.TrimSpace(d.Description) != "" {
		pdf.SetFont("Helvetica", "", 9)
		pdf.MultiCell(contentW, 4.5, tr(d.Description), "", "L", false)
	}

	// Progress
	section("Progress summary")
	boxW := (contentW - 8) / 3
	box := func(label, value, sub string) {
		x, y := pdf.GetXY()
		pdf.SetFillColor(241, 245, 249)
		pdf.RoundedRect(x, y, boxW, 22, 2, "1234", "F")
		pdf.SetXY(x+3, y+3)
		pdf.SetFont("Helvetica", "", 8)
		pdf.SetTextColor(100, 116, 139)
		pdf.CellFormat(boxW-6, 4, tr(strings.ToUpper(label)), "", 2, "L", false, 0, "")
		pdf.SetFont("Helvetica", "B", 16)
		pdf.SetTextColor(30, 41, 59)
		pdf.CellFormat(boxW-6, 8, tr(value), "", 2, "L", false, 0, "")
		pdf.SetFont("Helvetica", "", 7.5)
		pdf.SetTextColor(100, 116, 139)
		pdf.CellFormat(boxW-6, 4, tr(sub), "", 0, "L", false, 0, "")
		pdf.SetXY(x+boxW+4, y)
	}
	startY := pdf.GetY()
	box("Work completed", fmt.Sprintf("%.1f%%", d.PublishedProgress), "Weighted task completion")
	box("Planned by schedule", fmt.Sprintf("%.1f%%", d.PlannedProgress), "Expected at report date")
	variance := d.PublishedProgress - d.PlannedProgress
	box("Variance", fmt.Sprintf("%+.1f pts", variance), map[bool]string{true: "Ahead of / on schedule", false: "Behind schedule"}[variance >= -0.05])
	pdf.SetXY(margin, startY+26)

	bar := func(label string, pct float64, r, g, b int) {
		pdf.SetFont("Helvetica", "", 9)
		pdf.SetTextColor(30, 41, 59)
		pdf.CellFormat(55, 5, tr(label), "", 0, "L", false, 0, "")
		x, y := pdf.GetXY()
		w := contentW - 55 - 18
		pdf.SetFillColor(226, 232, 240)
		pdf.Rect(x, y+1, w, 3, "F")
		pdf.SetFillColor(r, g, b)
		if pct > 0 {
			pdf.Rect(x, y+1, w*clampPct(pct)/100, 3, "F")
		}
		pdf.SetX(x + w + 2)
		pdf.CellFormat(16, 5, fmt.Sprintf("%.1f%%", pct), "", 1, "R", false, 0, "")
	}
	bar("Work completed", d.PublishedProgress, br, bg, bb)
	bar("Planned by schedule", d.PlannedProgress, 148, 163, 184)
	if d.Adjustment != 0 {
		pdf.SetFont("Helvetica", "I", 8)
		pdf.SetTextColor(100, 116, 139)
		pdf.MultiCell(contentW, 4, tr(fmt.Sprintf("Includes a project-manager adjustment of %+.1f points on a calculated %.1f%%.", d.Adjustment, d.CalculatedProgress)), "", "L", false)
	}
	if len(d.Phases) > 0 {
		pdf.Ln(2)
		pdf.SetFont("Helvetica", "B", 9)
		pdf.CellFormat(contentW, 5, "Progress by phase", "", 1, "L", false, 0, "")
		for _, p := range d.Phases {
			bar(p.Name, p.Progress, br, bg, bb)
		}
	}

	table := func(headers []string, widths []float64, rows [][]string, highlight func(i int) bool) {
		pdf.SetFont("Helvetica", "B", 8.5)
		pdf.SetFillColor(br, bg, bb)
		pdf.SetTextColor(255, 255, 255)
		for i, h := range headers {
			pdf.CellFormat(widths[i], 6.5, tr(h), "", 0, "L", true, 0, "")
		}
		pdf.Ln(-1)
		pdf.SetFont("Helvetica", "", 8.5)
		for r, row := range rows {
			if pdf.GetY() > 270 {
				pdf.AddPage()
			}
			fill := r%2 == 1
			pdf.SetFillColor(248, 250, 252)
			if highlight != nil && highlight(r) {
				pdf.SetTextColor(185, 28, 28)
			} else {
				pdf.SetTextColor(30, 41, 59)
			}
			for i, c := range row {
				txt := tr(c)
				for pdf.GetStringWidth(txt) > widths[i]-2 && len(txt) > 3 {
					txt = txt[:len(txt)-4] + "..."
				}
				pdf.CellFormat(widths[i], 6, txt, "", 0, "L", fill, 0, "")
			}
			pdf.Ln(-1)
		}
		pdf.SetTextColor(30, 41, 59)
	}
	empty := func(msg string) {
		pdf.SetFont("Helvetica", "I", 9)
		pdf.SetTextColor(100, 116, 139)
		pdf.CellFormat(contentW, 6, tr(msg), "", 1, "L", false, 0, "")
		pdf.SetTextColor(30, 41, 59)
	}

	section("Milestones")
	if len(d.Milestones) == 0 {
		empty("No milestones defined.")
	} else {
		rows := [][]string{}
		for _, m := range d.Milestones {
			rows = append(rows, []string{m.Title, m.TargetDate, orDash(m.ActualDate), humanStatus(m.Status)})
		}
		table([]string{"Milestone", "Target", "Achieved", "Status"}, []float64{contentW - 90, 28, 28, 34}, rows, func(i int) bool { return d.Milestones[i].Status == "OVERDUE" })
	}

	section("Activities completed in the period")
	if len(d.Completed) == 0 {
		empty("No activities were completed in this period.")
	} else {
		rows := [][]string{}
		for _, a := range d.Completed {
			rows = append(rows, []string{a.Title, a.Phase, a.Date})
		}
		table([]string{"Activity", "Phase", "Completed"}, []float64{contentW - 78, 50, 28}, rows, nil)
	}

	section("Outstanding activities")
	if len(d.Outstanding) == 0 {
		empty("No outstanding activities.")
	} else {
		rows := [][]string{}
		for _, a := range d.Outstanding {
			rows = append(rows, []string{a.Title, a.Phase, a.Date, fmt.Sprintf("%d%%", a.Progress)})
		}
		table([]string{"Activity", "Phase", "Due", "Complete"}, []float64{contentW - 98, 50, 28, 20}, rows, func(i int) bool { return d.Outstanding[i].Overdue })
		pdf.SetFont("Helvetica", "I", 7.5)
		pdf.SetTextColor(100, 116, 139)
		pdf.CellFormat(contentW, 5, "Items in red are past their due date.", "", 1, "L", false, 0, "")
	}

	section("Challenges and corrective actions")
	if len(d.Challenges) == 0 {
		empty("No challenges were reported in this period.")
	} else {
		for _, c := range d.Challenges {
			pdf.SetFont("Helvetica", "B", 9)
			pdf.CellFormat(contentW, 5, tr(c.Period), "", 1, "L", false, 0, "")
			pdf.SetFont("Helvetica", "", 9)
			if c.Challenges != "" {
				pdf.MultiCell(contentW, 4.5, tr("Challenges: "+c.Challenges), "", "L", false)
			}
			if c.Corrective != "" {
				pdf.MultiCell(contentW, 4.5, tr("Corrective actions: "+c.Corrective), "", "L", false)
			}
			pdf.Ln(1.5)
		}
	}

	if d.Budget != nil {
		section("Budget (internal)")
		kv([][2]string{
			{"Approved budget", money(d.Budget.Currency, d.Budget.Approved)}, {"Recorded expenditure", money(d.Budget.Currency, d.Budget.Spent)},
			{"Remaining", money(d.Budget.Currency, d.Budget.Remaining)}, {"Utilisation", fmt.Sprintf("%.1f%%", d.Budget.Utilization)},
		})
	}

	if len(d.Photos) > 0 {
		section("Site photographs")
		colW := (contentW - 6) / 2
		imgH := colW * 0.66
		col := 0
		for i, ph := range d.Photos {
			if col == 0 && pdf.GetY()+imgH+10 > 280 {
				pdf.AddPage()
			}
			x := margin + float64(col)*(colW+6)
			y := pdf.GetY()
			name := fmt.Sprintf("photo-%d", i)
			opt := fpdf.ImageOptions{ImageType: "JPG", ReadDpi: false}
			info := registerSafely(pdf, name, opt, ph.Data)
			if info != nil && pdf.Ok() {
				w, h := info.Extent()
				scale := minF(colW/w, imgH/h)
				pdf.ImageOptions(name, x+(colW-w*scale)/2, y, w*scale, h*scale, false, opt, 0, "")
			} else {
				pdf.ClearError()
			}
			pdf.SetXY(x, y+imgH+1)
			pdf.SetFont("Helvetica", "", 8)
			pdf.SetTextColor(71, 85, 105)
			pdf.CellFormat(colW, 4, tr(ph.Caption), "", 0, "C", false, 0, "")
			if col == 1 {
				pdf.SetXY(margin, y+imgH+7)
			} else {
				pdf.SetXY(margin, y)
			}
			col = 1 - col
		}
		if col == 1 {
			pdf.SetY(pdf.GetY() + imgH + 7)
		}
	}

	pdf.Ln(4)
	pdf.SetFont("Helvetica", "", 8)
	pdf.SetTextColor(100, 116, 139)
	pdf.MultiCell(contentW, 4, tr(fmt.Sprintf("Prepared by %s. Figures are generated from live project records at %s.", d.GeneratedBy, d.GeneratedAt.UTC().Format("2 January 2006 15:04 UTC"))), "", "L", false)

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// normaliseImage decodes JPEG/PNG with the standard library (rejecting malformed files), flattens transparency
// onto white, downsizes very large images and re-encodes as JPEG so the PDF library only ever sees clean input.
func normaliseImage(data []byte) ([]byte, bool) {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, false
	}
	b := src.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 || b.Dx() > 12000 || b.Dy() > 12000 {
		return nil, false
	}
	step := 1
	for b.Dx()/step > 1600 {
		step++
	}
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx()/step, b.Dy()/step))
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
	for y := 0; y < dst.Bounds().Dy(); y++ {
		for x := 0; x < dst.Bounds().Dx(); x++ {
			c := src.At(b.Min.X+x*step, b.Min.Y+y*step)
			r, g, bl, a := c.RGBA()
			if a == 0xffff {
				dst.Set(x, y, c)
				continue
			}
			// alpha-composite over white
			inv := 0xffff - a
			dst.Set(x, y, color.RGBA64{R: uint16(r + inv), G: uint16(g + inv), B: uint16(bl + inv), A: 0xffff})
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 82}); err != nil {
		return nil, false
	}
	return out.Bytes(), true
}

func registerSafely(pdf *fpdf.Fpdf, name string, opt fpdf.ImageOptions, data []byte) (info *fpdf.ImageInfoType) {
	defer func() {
		if recover() != nil {
			info = nil
			pdf.ClearError()
		}
	}()
	clean, ok := normaliseImage(data)
	if !ok {
		return nil
	}
	return pdf.RegisterImageOptionsReader(name, opt, bytes.NewReader(clean))
}

func clampPct(p float64) float64 {
	if p < 0 {
		return 0
	}
	if p > 100 {
		return 100
	}
	return p
}

func minF(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

func money(cur string, v float64) string {
	neg := v < 0
	if neg {
		v = -v
	}
	whole := int64(v)
	frac := int64((v-float64(whole))*100 + 0.5)
	if frac == 100 {
		whole++
		frac = 0
	}
	s := strconv.FormatInt(whole, 10)
	var out []byte
	for i, c := range []byte(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, c)
	}
	sign := ""
	if neg {
		sign = "-"
	}
	return fmt.Sprintf("%s%s %s.%02d", sign, cur, out, frac)
}
