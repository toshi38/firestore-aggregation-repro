# Firestore AggregationQuery Type Reproduction

Minimal reproduction for [googleapis/google-cloud-go#13646](https://github.com/googleapis/google-cloud-go/issues/13646) — `AggregationQuery.Get()` returns `*firestorepb.Value` proto types instead of native Go types (`int64`, `float64`), unlike every other read path in the client.

## The Issue

Regular document reads convert proto values to native Go types via `createFromProtoValue()`:

```
DocumentRef.Get() → Data() → int64, float64, string, bool
```

Aggregation queries skip this conversion:

```
AggregationQuery.Get() → *firestorepb.Value (raw proto)
```

This affects all aggregation types (COUNT, SUM, AVG) on both production Firestore and the emulator.

## Prerequisites

- Go 1.24+
- GCP project with a Firestore database
- `gcloud` authenticated (`gcloud auth application-default login`)
- Docker (for emulator tests via testcontainers)

## Setup

Create a Firestore database with Terraform (optional — use an existing one if you prefer):

```bash
cd tf
terraform init
terraform apply -var="project_id=<your-project>" -var="database_name=<db-name>"
```

## Run

```bash
go run main.go -project=<your-project> -database=<db-name>
```

## Tests

Emulator only (requires Docker):

```bash
go test -v -run TestAggregationTypes_Emulator -timeout 120s
```

Production only:

```bash
GCP_PROJECT=<your-project> FIRESTORE_DATABASE=<db-name> \
  go test -v -run TestAggregationTypes_Production -timeout 120s
```

Side-by-side comparison (emulator vs production):

```bash
GCP_PROJECT=<your-project> FIRESTORE_DATABASE=<db-name> \
  go test -v -run TestAggregationTypes_Comparison -timeout 120s
```

## Proposed Fix

[googleapis/google-cloud-go#13651](https://github.com/googleapis/google-cloud-go/pull/13651) — adds the missing `createFromProtoValue()` call in `query.go` at the aggregation result loop.
