Test Data for CreditScore AI

This folder contains sample input documents to exercise the extractor and scoring logic of the CLI. All files are plain text (.txt) so you can easily view and edit them. Use one or more with the -file flag.

Example commands:

- Single file
  go run . -file testdata/excellent_profile.txt

- Multiple files merged
  go run . -file testdata/multi_doc/utilization.txt -file testdata/multi_doc/history_and_ages.txt

- With an assumed total payment count when not present in the docs
  go run . -file testdata/thin_file_minimal.txt -assumeTotalPayments 120

Files overview:
- excellent_profile.txt: Near-excellent metrics (very low utilization, no lates, diverse mix).
- good_profile.txt: Strong metrics with modest inquiries and moderate ages.
- fair_profile_high_util.txt: Main weakness is high utilization; other metrics decent.
- poor_profile_derog.txt: Demonstrates penalties for derogatory marks and late payments.
- thin_file_minimal.txt: Very little information to test missing data handling.
- ages_in_months.txt: Ages expressed in months to verify month-to-year conversion.
- multi_doc/: Two files that split metrics across documents to test merging behavior.

Notes on extraction keywords used by the app:
- Utilization lines contain a percentage, e.g., "Utilization: 12%".
- Late payments may include a total ("Late payments: N") and/or breakdowns like "30-day late: 1".
- Derogatory events can be specified as a count ("Derogatory marks: 1") or mentioned via keywords (collections, charge-off, bankrupt).
- Inquiries can be stated as "Inquiries: N" or "Hard pulls: N".
- Ages use phrases like "Oldest account" or "Average age" in years or months.
- Mix and counts: "Installment accounts: N", "Revolving accounts: N", "Mortgage accounts: N", "Open accounts: N", "Closed accounts: N".
