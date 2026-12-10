# Stage 8.5B.3 evidence

Read the [verification report](../stage_8_5b_3_verification_report.md) before
interpreting these cases. Failed/partial diagnostics remain failed/partial;
equal-load replica screens are distinct from sustained tests and recovery probes.

`manifest.json` records the exact source and stored SHA256/byte length for each
artifact. Large JSON/JSONL files are losslessly gzip-compressed; the decompressed
bytes match the original. JSON metadata may retain its original UTF-8 or UTF-16
BOM. Python `json.loads(path.read_bytes())` detects either; for compressed JSON use
`json.loads(gzip.decompress(path.read_bytes()))`. JSONL resources are UTF-8 lines.
Invalid monitoring diagnostics are deliberately preserved, not silently repaired.

`checks/` contains execution/test counts, both Linux race attempts, coverage,
source snapshots, preservation and cleanup evidence. A failed initial Linux
address-guard run is followed by the complete corrected run; only the latter
satisfies the Linux race gate. Profile bytes and private environment files are
excluded. Retained test executables are hashed without inventing associations
for early executions that lacked per-run binary provenance.

These are local synthetic measurements, not cloud/HA capacity certifications,
production SLAs or authorization to purchase infrastructure.
