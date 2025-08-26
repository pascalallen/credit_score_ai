package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/ledongthuc/pdf"
)

// This application parses user-provided documents (PDF or TXT) containing credit data
// and computes a FICO-like credit score (range 300-850) using public factor weights:
// - Payment history: 35%
// - Amounts owed / Utilization: 30%
// - Length of credit history: 15%
// - New credit / Inquiries: 10%
// - Credit mix: 10%
//
// It uses heuristic regex extraction from the document text. Provide documents that include
// common terms like "utilization", "late payments", "derogatory marks", "inquiries",
// "oldest account age", etc., as seen in credit reports.

// CreditData holds extracted credit metrics.
type CreditData struct {
	LatePayments        int
	TotalPayments       int // optional; if 0, we only use LatePayments count
	DerogatoryMarks     int
	UtilizationPercent  float64 // 0-100
	OldestAccountYears  float64
	AverageAccountYears float64
	RecentInquiries     int // last 12 months
	OpenAccounts        int
	ClosedAccounts      int
	InstallmentAccounts int
	RevolvingAccounts   int
	MortgageAccounts    int
}

// ExtractionResult provides parsed text and the data.
type ExtractionResult struct {
	Text  string
	Data  CreditData
	Notes []string
}

func main() {
	var files multiFlag
	var explain bool
	var assumeTotalPayments int
	var help bool

	flag.Var(&files, "file", "Path to a document (.pdf or .txt). You can pass -file multiple times.")
	flag.BoolVar(&explain, "explain", true, "Print factor breakdown and extraction notes.")
	flag.IntVar(&assumeTotalPayments, "assumeTotalPayments", 0, "If your document lacks total payments count, assume this many to compute a late rate.")
	flag.BoolVar(&help, "h", false, "Show help")
	flag.Parse()

	if help || len(files) == 0 {
		fmt.Println("CreditScore AI (Go) - Compute a credit score from your credit report PDFs or text.")
		fmt.Println("Usage: go run . -file report.pdf [-file other.txt] [-explain] [-assumeTotalPayments N]")
		return
	}

	var combined ExtractionResult
	for _, f := range files {
		res, err := extractFromFile(f)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error reading %s: %v\n", f, err)
			continue
		}
		combined.Text += "\n" + res.Text
		combined.Notes = append(combined.Notes, fmt.Sprintf("Parsed %s", f))
		mergeCreditData(&combined.Data, res.Data)
	}

	// If total payments not provided anywhere, allow user assumption
	if combined.Data.TotalPayments == 0 && assumeTotalPayments > 0 {
		combined.Data.TotalPayments = assumeTotalPayments
		combined.Notes = append(combined.Notes, fmt.Sprintf("Assumed total payments: %d (via flag)", assumeTotalPayments))
	}

	score, breakdown := scoreCredit(combined.Data)

	fmt.Printf("\nEstimated Credit Score: %d\n", score)
	if explain {
		fmt.Println("\nBreakdown:")
		for _, line := range breakdown {
			fmt.Println(" - ", line)
		}
		if len(combined.Notes) > 0 {
			fmt.Println("\nExtraction notes:")
			for _, n := range combined.Notes {
				fmt.Println(" * ", n)
			}
		}
	}
}

// multiFlag collects repeated -file args.
type multiFlag []string

func (m *multiFlag) String() string { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error {
	*m = append(*m, v)
	return nil
}

func extractFromFile(path string) (ExtractionResult, error) {
	text := ""
	textNotes := []string{}
	extension := strings.ToLower(filepath.Ext(path))
	switch extension {
	case ".pdf":
		pdfText, err := pdfToText(path)
		if err != nil {
			return ExtractionResult{}, err
		}
		text = pdfText
		textNotes = append(textNotes, "Read PDF text")
	case ".txt", ".text", "":
		b, err := os.ReadFile(path)
		if err != nil {
			return ExtractionResult{}, err
		}
		text = string(b)
		textNotes = append(textNotes, "Read plain text")
	default:
		// Try reading as text
		b, err := os.ReadFile(path)
		if err != nil {
			return ExtractionResult{}, fmt.Errorf("unsupported file type %s and cannot read as text: %w", extension, err)
		}
		text = string(b)
		textNotes = append(textNotes, "Read as text (unknown extension)")
	}

	data := parseCreditData(text)
	return ExtractionResult{Text: text, Data: data, Notes: textNotes}, nil
}

func pdfToText(path string) (string, error) {
	f, r, err := pdf.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	var b strings.Builder
	// Iterate through pages and extract text
	numPage := r.NumPage()
	for i := 1; i <= numPage; i++ {
		p := r.Page(i)
		if p.V.IsNull() {
			continue
		}
		content, err := p.GetPlainText(nil)
		if err != nil {
			return "", err
		}
		b.WriteString(content)
		b.WriteString("\n")
	}
	return b.String(), nil
}

func copyTo(w io.Writer, r io.Reader) {
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 0, 1024), 1024*1024)
	for s.Scan() {
		fmt.Fprintln(w, s.Text())
	}
}

func mergeCreditData(dst *CreditData, src CreditData) {
	// We sum counts and take maxima for ages if they differ.
	dst.LatePayments += src.LatePayments
	dst.TotalPayments += src.TotalPayments
	dst.DerogatoryMarks += src.DerogatoryMarks
	if src.UtilizationPercent > 0 {
		// If multiple docs provide utilization, take the latest (use src)
		dst.UtilizationPercent = src.UtilizationPercent
	}
	if src.OldestAccountYears > dst.OldestAccountYears {
		dst.OldestAccountYears = src.OldestAccountYears
	}
	if src.AverageAccountYears > 0 {
		dst.AverageAccountYears = src.AverageAccountYears
	}
	dst.RecentInquiries += src.RecentInquiries
	dst.OpenAccounts += src.OpenAccounts
	dst.ClosedAccounts += src.ClosedAccounts
	dst.InstallmentAccounts += src.InstallmentAccounts
	dst.RevolvingAccounts += src.RevolvingAccounts
	dst.MortgageAccounts += src.MortgageAccounts
}

// parseCreditData uses heuristic regex patterns to extract metrics from text.
func parseCreditData(text string) CreditData {
	t := strings.ToLower(text)
	cd := CreditData{}

	// Regex helpers
	rePercent := regexp.MustCompile(`(?i)(utilization|credit\s*utilization|balance\s*/\s*limit|revolving\s*utilization)[^\n\r%]*?(\d{1,3}(?:\.\d+)?)\s*%`)
	reLateTotal := regexp.MustCompile(`(?i)(late\s*payments?)\D+(\d+)`)
	reThirtySixtyNinety := regexp.MustCompile(`(?i)(30[-\s]*day\s*late)\D*(\d+)|(60[-\s]*day\s*late)\D*(\d+)|(90[-\s]*day\s*late)\D*(\d+)`)
	reDerog := regexp.MustCompile(`(?i)(derogatory\s*marks?)\D+(\d+)|collections?|charge-?off|bankrupt`) // keyword catches
	reInquiries := regexp.MustCompile(`(?i)(inquiries?|hard\s*pulls?)\D+(\d+)`)
	reOldestYears := regexp.MustCompile(`(?i)(oldest\s*account|oldest\s*tradeline)[^\n\r]*?(\d{1,2})\s*(years?|yrs?)`)
	reOldestMonths := regexp.MustCompile(`(?i)(oldest\s*account|oldest\s*tradeline)[^\n\r]*?(\d{1,3})\s*(months?|mos?)`)
	reAvgYears := regexp.MustCompile(`(?i)(average\s*age|avg\s*age)[^\n\r]*?(\d{1,2})\s*(years?|yrs?)`)
	reAvgMonths := regexp.MustCompile(`(?i)(average\s*age|avg\s*age)[^\n\r]*?(\d{1,3})\s*(months?|mos?)`)
	reAccounts := regexp.MustCompile(`(?i)(open\s*accounts?)\D+(\d+)|(closed\s*accounts?)\D+(\d+)`)
	reTypes := regexp.MustCompile(`(?i)(installment\s*accounts?)\D+(\d+)|(revolving\s*accounts?)\D+(\d+)|(mortgage\s*accounts?)\D+(\d+)`)
	reOnTime := regexp.MustCompile(`(?i)(on[-\s]*time\s*payments?)\D+(\d+)`) // may help derive total payments

	// Utilization
	if m := rePercent.FindStringSubmatch(t); len(m) > 2 {
		cd.UtilizationPercent, _ = strconv.ParseFloat(m[2], 64)
	}

	// Late payments aggregate
	lateCount := 0
	if m := reLateTotal.FindStringSubmatch(t); len(m) > 2 {
		lateCount, _ = strconv.Atoi(m[2])
	}
	// 30/60/90-day specifics
	for _, m := range reThirtySixtyNinety.FindAllStringSubmatch(t, -1) {
		// matches in groups 2,4,6
		for _, idx := range []int{2, 4, 6} {
			if idx < len(m) && m[idx] != "" {
				v, _ := strconv.Atoi(m[idx])
				lateCount += v
			}
		}
	}
	cd.LatePayments = lateCount

	// Derogatory marks: if explicit number capture, use it; otherwise count keywords
	derogCount := 0
	for _, m := range reDerog.FindAllStringSubmatchIndex(t, -1) {
		// If there is a number after phrase, attempt to parse
		segment := t[m[0]:m[1]]
		nums := regexp.MustCompile(`\d+`).FindAllString(segment, -1)
		if len(nums) > 0 {
			v, _ := strconv.Atoi(nums[0])
			derogCount += v
		} else {
			derogCount += 1
		}
	}
	cd.DerogatoryMarks = derogCount

	// Inquiries
	if m := reInquiries.FindStringSubmatch(t); len(m) > 2 {
		cd.RecentInquiries, _ = strconv.Atoi(m[2])
	}

	// Ages
	if m := reOldestYears.FindStringSubmatch(t); len(m) > 2 {
		v, _ := strconv.Atoi(m[2])
		cd.OldestAccountYears = float64(v)
	}
	if m := reOldestMonths.FindStringSubmatch(t); len(m) > 2 {
		v, _ := strconv.Atoi(m[2])
		cd.OldestAccountYears = math.Max(cd.OldestAccountYears, float64(v)/12.0)
	}
	if m := reAvgYears.FindStringSubmatch(t); len(m) > 2 {
		v, _ := strconv.Atoi(m[2])
		cd.AverageAccountYears = float64(v)
	}
	if m := reAvgMonths.FindStringSubmatch(t); len(m) > 2 {
		v, _ := strconv.Atoi(m[2])
		cd.AverageAccountYears = math.Max(cd.AverageAccountYears, float64(v)/12.0)
	}

	// Accounts counts
	for _, m := range reAccounts.FindAllStringSubmatch(t, -1) {
		if len(m) >= 3 && m[1] != "" {
			v, _ := strconv.Atoi(m[2])
			cd.OpenAccounts += v
		}
		if len(m) >= 5 && m[3] != "" {
			v, _ := strconv.Atoi(m[4])
			cd.ClosedAccounts += v
		}
	}
	for _, m := range reTypes.FindAllStringSubmatch(t, -1) {
		if len(m) >= 3 && m[1] != "" {
			v, _ := strconv.Atoi(m[2])
			cd.InstallmentAccounts += v
		}
		if len(m) >= 5 && m[3] != "" {
			v, _ := strconv.Atoi(m[4])
			cd.RevolvingAccounts += v
		}
		if len(m) >= 7 && m[5] != "" {
			v, _ := strconv.Atoi(m[6])
			cd.MortgageAccounts += v
		}
	}

	// Try to derive TotalPayments from on-time + late if present
	if m := reOnTime.FindStringSubmatch(t); len(m) > 2 {
		onTime, _ := strconv.Atoi(m[2])
		if cd.LatePayments > 0 || onTime > 0 {
			cd.TotalPayments = onTime + cd.LatePayments
		}
	}

	return cd
}

// scoreCredit computes a FICO-like score and returns an integer score and human-readable breakdown.
func scoreCredit(d CreditData) (int, []string) {
	// Weights based on public info similar to FICO: 35/30/15/10/10
	const (
		wPayment = 0.35
		wUtil    = 0.30
		wLength  = 0.15
		wNew     = 0.10
		wMix     = 0.10
	)
	breakdown := []string{}

	// Payment history subscore
	ph := paymentHistorySubscore(d)
	breakdown = append(breakdown, fmt.Sprintf("Payment history: %.0f%% of model -> %.1f/1.0", wPayment*100, ph))

	// Utilization subscore
	u := utilizationSubscore(d.UtilizationPercent)
	utilText := fmt.Sprintf("Utilization %.1f%%", d.UtilizationPercent)
	breakdown = append(breakdown, fmt.Sprintf("Amounts owed (utilization): %.0f%% -> %.1f/1.0 (%s)", wUtil*100, u, utilText))

	// Length subscore
	l := lengthSubscore(d.OldestAccountYears, d.AverageAccountYears)
	breakdown = append(breakdown, fmt.Sprintf("Length of credit: %.0f%% -> %.1f/1.0 (oldest %.1fy, avg %.1fy)", wLength*100, l, d.OldestAccountYears, d.AverageAccountYears))

	// New credit subscore
	n := newCreditSubscore(d.RecentInquiries)
	breakdown = append(breakdown, fmt.Sprintf("New credit (inquiries): %.0f%% -> %.1f/1.0 (%d inquiries)", wNew*100, n, d.RecentInquiries))

	// Mix subscore
	m := mixSubscore(d.InstallmentAccounts, d.RevolvingAccounts, d.MortgageAccounts)
	breakdown = append(breakdown, fmt.Sprintf("Credit mix: %.0f%% -> %.1f/1.0 (inst %d, rev %d, mort %d)", wMix*100, m, d.InstallmentAccounts, d.RevolvingAccounts, d.MortgageAccounts))

	// Weighted sum to [0,1]
	norm := wPayment*ph + wUtil*u + wLength*l + wNew*n + wMix*m

	// Map to 300..850
	score := int(math.Round(300 + norm*550))
	if score < 300 {
		score = 300
	}
	if score > 850 {
		score = 850
	}

	// Add flags for missing data
	missing := []string{}
	if d.TotalPayments == 0 && d.LatePayments > 0 {
		missing = append(missing, "total payments count (late rate assumed via counts only)")
	}
	if d.UtilizationPercent == 0 {
		missing = append(missing, "utilization %")
	}
	if d.OldestAccountYears == 0 && d.AverageAccountYears == 0 {
		missing = append(missing, "age of accounts")
	}
	if len(missing) > 0 {
		breakdown = append(breakdown, "Note: Missing "+strings.Join(missing, ", ")+"; estimates may be less accurate.")
	}

	return score, breakdown
}

func paymentHistorySubscore(d CreditData) float64 {
	// Start with 1.0 and penalize for lates and derogatory marks.
	// If we know total payments, compute late rate; else use counts heuristic.
	lateRate := 0.0
	if d.TotalPayments > 0 {
		lateRate = float64(d.LatePayments) / float64(d.TotalPayments)
	} else if d.LatePayments > 0 {
		// Assume a moderate base of 100 payments if none provided
		lateRate = float64(d.LatePayments) / 100.0
	}
	// Map lateRate to score: 0% -> 1.0, 1% -> ~0.9, 5% -> ~0.6, 10% -> ~0.3, >=20% -> ~0.0
	s := 1.0 - smoothstep(lateRate, 0.00, 0.20)
	if s < 0 {
		s = 0
	}

	// Derogatory marks heavy penalty: each mark reduces by 0.15 up to 0.6
	derogPenalty := math.Min(float64(d.DerogatoryMarks)*0.15, 0.6)
	s -= derogPenalty
	if s < 0 {
		s = 0
	}
	return s
}

func utilizationSubscore(utilPercent float64) float64 {
	if utilPercent <= 0 {
		return 0.7 // unknown utilization; assume neutral-ish
	}
	u := utilPercent
	// Piecewise mapping inspired by common lender guidance
	switch {
	case u <= 1:
		return 1.0
	case u <= 10:
		return 0.95
	case u <= 30:
		return 0.85
	case u <= 50:
		return 0.6
	case u <= 75:
		return 0.35
	case u <= 100:
		return 0.1
	default:
		return 0.05 // over-the-limit
	}
}

func lengthSubscore(oldestYears, avgYears float64) float64 {
	// Normalize oldest account: 0y -> 0, 12y -> 1 (cap)
	oldest := clamp(oldestYears/12.0, 0, 1)
	// Average age helps: 0y -> 0, 7y -> 1 cap
	avg := clamp(avgYears/7.0, 0, 1)
	// Combine with more weight to oldest
	return clamp(0.65*oldest+0.35*avg, 0, 1)
}

func newCreditSubscore(inquiries int) float64 {
	switch {
	case inquiries <= 0:
		return 1.0
	case inquiries == 1:
		return 0.9
	case inquiries == 2:
		return 0.8
	case inquiries == 3:
		return 0.65
	case inquiries == 4:
		return 0.5
	case inquiries == 5:
		return 0.35
	default:
		return 0.2
	}
}

func mixSubscore(inst, rev, mort int) float64 {
	types := 0
	if inst > 0 {
		types++
	}
	if rev > 0 {
		types++
	}
	if mort > 0 {
		types++
	}
	switch types {
	case 0:
		return 0.3
	case 1:
		return 0.6
	case 2:
		return 0.85
	case 3:
		return 1.0
	default:
		return 1.0
	}
}

// Utilities
func clamp(x, lo, hi float64) float64 {
	if x < lo {
		return lo
	}
	if x > hi {
		return hi
	}
	return x
}

// Smoothstep mapping from [edge0, edge1] to [0,1]
func smoothstep(x, edge0, edge1 float64) float64 {
	if edge0 == edge1 {
		return 0
	}
	t := clamp((x-edge0)/(edge1-edge0), 0, 1)
	return t * t * (3 - 2*t)
}

// --- Optional helpers for tests or future extension ---

// parseKeyValueLines can extract explicit key: value patterns
func parseKeyValueLines(lines []string, key string) (string, error) {
	k := strings.ToLower(key)
	for _, ln := range lines {
		l := strings.ToLower(strings.TrimSpace(ln))
		if strings.HasPrefix(l, k+":") {
			return strings.TrimSpace(strings.TrimPrefix(ln, key+":")), nil
		}
	}
	return "", errors.New("not found")
}
