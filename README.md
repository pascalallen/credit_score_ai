# CreditScore AI (Go)

An experimental, local-first CLI that parses your credit report documents (PDF or TXT) and estimates a FICO-like credit score based on publicly documented factor weights. It extracts common credit metrics using heuristics and regular expressions and then combines them into a score between 300 and 850.

Important: This app is not affiliated with FICO, the credit bureaus, or any lender. It provides an educational estimate only and should not be used for financial decisions.


## Features
- Parse multiple PDFs and/or text files in a single run; results are merged.
- Heuristic extraction of key metrics commonly found in credit reports:
  - Payment history (late payments, derogatory marks)
  - Amounts owed (revolving utilization %)
  - Length of credit (oldest account age, average age)
  - New credit (recent hard inquiries)
  - Credit mix (installment, revolving, mortgage counts)
- FICO-like weighting: 35% payment history, 30% utilization, 15% length, 10% new credit, 10% mix.
- Human-readable breakdown and extraction notes to explain the estimate.


## Requirements
- Go 1.24.x (module declares toolchain go1.24.6). You can use the bundled toolchain support or install Go yourself from https://go.dev/dl/.
- For PDF extraction: github.com/ledongthuc/pdf (automatically downloaded via `go mod tidy`/`go build`).


## Install / Build
Clone the repository and build:

```bash
git clone <this-repo-url> credit_score_ai
cd credit_score_ai

# Option A: run directly
go run . -h

# Option B: build a binary
go build -o credit-score-ai .
./credit-score-ai -h
```

If Go suggests downloading the toolchain, allow it (Go 1.24.6).


## Usage
Basic:

```bash
go run . -file report.pdf
```

Multiple files (merged):

```bash
go run . -file report1.pdf -file report2.txt
```

Flags:
- `-file <path>`: Path to a document (.pdf or .txt). You can pass `-file` multiple times.
- `-explain` (default: true): Print factor breakdown and extraction notes.
- `-assumeTotalPayments <N>`: If your document lacks a total payments count, assume this many to compute a late rate.
- `-h`: Show short help text.

Example output:

```
Estimated Credit Score: 736

Breakdown:
  -  Payment history: 35% of model -> 0.9/1.0
  -  Amounts owed (utilization): 30% -> 0.85/1.0 (Utilization 12.0%)
  -  Length of credit: 15% -> 0.7/1.0 (oldest 8.0y, avg 4.5y)
  -  New credit (inquiries): 10% -> 0.8/1.0 (2 inquiries)
  -  Credit mix: 10% -> 1.0/1.0 (inst 2, rev 5, mort 1)

Extraction notes:
  *  Parsed report.pdf
```


## Testing with the Bundled Test Data
You can quickly try the CLI using the sample documents in the testdata/ folder. These files are crafted to trigger the extractor and show different score outcomes.

Quick commands:

```bash
# Excellent/near-excellent profile
go run . -file testdata/excellent_profile.txt

# Good profile with explanation output
go run . -file testdata/good_profile.txt -explain

# Fair profile driven by high utilization
go run . -file testdata/fair_profile_high_util.txt

# Poor profile with derogatory marks and lates
go run . -file testdata/poor_profile_derog.txt

# Very thin file; assume a total payments count to compute late rate
go run . -file testdata/thin_file_minimal.txt -assumeTotalPayments 120

# Merge metrics from multiple documents in one run
go run . -file testdata/multi_doc/utilization.txt -file testdata/multi_doc/history_and_ages.txt
```

See testdata/README.md for what each sample contains and additional notes.


## What to Put in Your Document
The extractor looks for common phrases and numbers typically found in consumer credit reports. Helpful terms include:
- Utilization or revolving utilization (e.g., "utilization 12%")
- Late payments, 30/60/90-day late counts (e.g., "30-day late: 1")
- Derogatory marks, collections, charge-off, bankrupt
- Inquiries / hard pulls (e.g., "hard inquiries: 2")
- Oldest account age, average account age (in years or months)
- Account counts: open accounts, closed accounts
- Account types: installment accounts, revolving accounts, mortgage accounts

PDFs are parsed to text via github.com/ledongthuc/pdf. If you run into parsing issues, you can copy the relevant text from the PDF into a `.txt` file and pass that instead.


## Extraction Details (Heuristics)
Heuristic regular expressions are used to parse values. Examples:
- Utilization: `(utilization|credit\s*utilization|balance\s*/\s*limit|revolving\s*utilization) ... (\d+(\.\d+)?)%`
- Late payments: `late payments: <n>` and sums of `30-day late`, `60-day late`, `90-day late`
- Derogatory marks: either explicit counts (e.g., "derogatory marks: 1") or keyword hits (collections, charge-off, bankrupt)
- Inquiries: `inquiries: <n>` or `hard pulls: <n>`
- Ages: "oldest account" / "average age" in years or months
- Account counts/types: "open accounts", "closed accounts", and counts for installment/revolving/mortgage

When total on-time payments are provided, the late rate is computed as late/total. If not, you can supply `-assumeTotalPayments N` or it will heuristically assume a base of 100 to normalize late counts.


## Scoring Methodology (Approximate)
A normalized score in [0, 1] is computed as a weighted sum of subscores and then mapped to [300, 850]:
- Payment history (35%):
  - Late rate penalty using a smoothstep curve from 0% late (best) to 20% late (worst).
  - Derogatory marks penalize by 0.15 each, capped at 0.6 total.
- Utilization (30%): piecewise mapping following common guidance (≤1%: best; 10%: great; 30%: good; 50%: fair; 75%: poor; >100%: very poor).
- Length (15%): combines oldest account age (cap ~12y) and average age (cap ~7y).
- New credit (10%): fewer recent inquiries is better.
- Mix (10%): more types present (installment/revolving/mortgage) is better.

The final estimated score is `300 + norm*550` and then clipped to [300, 850]. Missing data triggers a note and uses neutral heuristics where possible.


## Limitations and Disclaimer
- This is an approximation for educational purposes only; lenders use proprietary models and additional data.
- Text extraction from PDFs can be imperfect; manual text `.txt` input may yield better results.
- Heuristics may mis-parse or miss data depending on formatting and wording.
- Do not rely on this estimate for financial decisions.


## Privacy
- Your documents are processed locally by the CLI. No data is sent to remote servers by this tool.
- Always review your files before sharing or storing them.


## Development
Run static analysis and build:

```bash
go vet ./...
go build ./...
```

Run with sample text:

```bash
cat > sample.txt << 'EOF'
Utilization: 12%
Late payments: 1
30-day late: 1
Derogatory marks: 0
Hard inquiries: 2
Oldest account: 8 years
Average age: 4 years
Open accounts: 7
Installment accounts: 2
Revolving accounts: 5
Mortgage accounts: 1
EOF

go run . -file sample.txt -explain
```


## Testing Ideas
- Vary utilization (1%, 10%, 30%, 50%, 90%) to observe subscore changes.
- Compare results with and without `-assumeTotalPayments`.
- Provide months instead of years for ages to verify conversion.
- Include or exclude derogatory marks and observe penalties.


## Acknowledgments
- PDF text extraction: https://github.com/ledongthuc/pdf
- Public credit scoring factor descriptions from FICO and various lender/fintech educational resources.


## License
This project is provided as-is, without warranty. Choose and add a license if you plan to distribute it.
