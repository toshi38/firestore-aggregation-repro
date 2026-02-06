package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"

	"cloud.google.com/go/firestore"
	"cloud.google.com/go/firestore/apiv1/firestorepb"
)

func main() {
	projectID := flag.String("project", "", "GCP project ID")
	database := flag.String("database", "aggregation-repro", "Firestore database name")
	flag.Parse()

	if *projectID == "" {
		fmt.Fprintln(os.Stderr, "Usage: go run main.go -project=<project-id> [-database=<db-name>]")
		os.Exit(1)
	}

	ctx := context.Background()

	client, err := firestore.NewClientWithDatabase(ctx, *projectID, *database)
	if err != nil {
		log.Fatalf("Failed to create Firestore client: %v", err)
	}
	defer client.Close()

	// Step 1: Seed test data
	fmt.Println("=== Step 1: Seeding test data ===")
	col := client.Collection("items")
	testDocs := []map[string]interface{}{
		{"name": "item-a", "active": true, "weight": 3.5, "count": 10},
		{"name": "item-b", "active": true, "weight": 7.2, "count": 20},
		{"name": "item-c", "active": false, "weight": 1.1, "count": 5},
	}
	for i, doc := range testDocs {
		_, err := col.Doc(fmt.Sprintf("doc-%d", i+1)).Set(ctx, doc)
		if err != nil {
			log.Fatalf("Failed to write doc-%d: %v", i+1, err)
		}
	}
	fmt.Println("Wrote 3 documents")

	// Step 2: Regular document read — should return native Go types
	fmt.Println("\n=== Step 2: Regular document read (DocumentRef.Get) ===")
	snap, err := col.Doc("doc-1").Get(ctx)
	if err != nil {
		log.Fatalf("Failed to get doc: %v", err)
	}
	data := snap.Data()
	for k, v := range data {
		fmt.Printf("  field=%q  type=%T  value=%v\n", k, v, v)
	}

	// Step 3: Aggregation query — COUNT
	fmt.Println("\n=== Step 3: Aggregation query — COUNT ===")
	query := col.Where("active", "==", true)
	countResult, err := query.NewAggregationQuery().WithCount("total_count").Get(ctx)
	if err != nil {
		log.Fatalf("COUNT aggregation failed: %v", err)
	}

	countVal := countResult["total_count"]
	fmt.Printf("  key=%q  type=%T  value=%v\n", "total_count", countVal, countVal)

	switch v := countVal.(type) {
	case int64:
		fmt.Printf("  -> Native Go type (int64): %d\n", v)
	case *firestorepb.Value:
		fmt.Printf("  -> Proto type (*firestorepb.Value): integer_value=%d\n", v.GetIntegerValue())
		fmt.Println("  !! Potential issue: aggregation returns proto type, not native Go type")
	default:
		fmt.Printf("  -> Unknown type: %T\n", countVal)
	}

	// Step 4: Aggregation query — SUM (no Where filter to avoid composite index requirement)
	fmt.Println("\n=== Step 4: Aggregation query — SUM (all docs) ===")
	allDocs := col.Limit(100) // simple query, no composite index needed
	sumResult, err := allDocs.NewAggregationQuery().WithSum("weight", "weight_sum").Get(ctx)
	if err != nil {
		log.Fatalf("SUM aggregation failed: %v", err)
	}

	sumVal := sumResult["weight_sum"]
	fmt.Printf("  key=%q  type=%T  value=%v\n", "weight_sum", sumVal, sumVal)

	switch v := sumVal.(type) {
	case float64:
		fmt.Printf("  -> Native Go type (float64): %f\n", v)
	case *firestorepb.Value:
		fmt.Printf("  -> Proto type (*firestorepb.Value): double_value=%f\n", v.GetDoubleValue())
		fmt.Println("  !! Potential issue: aggregation returns proto type, not native Go type")
	default:
		fmt.Printf("  -> Unknown type: %T\n", sumVal)
	}

	// Step 5: Aggregation query — AVG (no Where filter)
	fmt.Println("\n=== Step 5: Aggregation query — AVG (all docs) ===")
	avgResult, err := allDocs.NewAggregationQuery().WithAvg("weight", "weight_avg").Get(ctx)
	if err != nil {
		log.Fatalf("AVG aggregation failed: %v", err)
	}

	avgVal := avgResult["weight_avg"]
	fmt.Printf("  key=%q  type=%T  value=%v\n", "weight_avg", avgVal, avgVal)

	switch v := avgVal.(type) {
	case float64:
		fmt.Printf("  -> Native Go type (float64): %f\n", v)
	case *firestorepb.Value:
		fmt.Printf("  -> Proto type (*firestorepb.Value): double_value=%f\n", v.GetDoubleValue())
		fmt.Println("  !! Potential issue: aggregation returns proto type, not native Go type")
	default:
		fmt.Printf("  -> Unknown type: %T\n", avgVal)
	}

	// Step 6: Combined aggregation (COUNT only, avoids index requirement)
	fmt.Println("\n=== Step 6: Combined aggregation (COUNT + SUM + AVG, all docs) ===")
	combined, err := allDocs.NewAggregationQuery().
		WithCount("c").
		WithSum("count", "s").
		WithAvg("count", "a").
		Get(ctx)
	if err != nil {
		log.Fatalf("Combined aggregation failed: %v", err)
	}

	for k, v := range combined {
		fmt.Printf("  key=%q  type=%T  value=%v\n", k, v, v)
	}

	// Summary
	fmt.Println("\n=== Summary ===")
	fmt.Println("Regular reads return native Go types (int64, float64, string, bool)")
	fmt.Println("Aggregation queries should also return native Go types")
	fmt.Println("If you see *firestorepb.Value above, the potential issue is confirmed.")

	// Cleanup
	fmt.Println("\n=== Cleanup ===")
	for i := range testDocs {
		_, err := col.Doc(fmt.Sprintf("doc-%d", i+1)).Delete(ctx)
		if err != nil {
			log.Printf("Failed to delete doc-%d: %v", i+1, err)
		}
	}
	fmt.Println("Deleted test documents")
}
