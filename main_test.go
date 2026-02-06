package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	"cloud.google.com/go/firestore"
	"cloud.google.com/go/firestore/apiv1/firestorepb"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
	"google.golang.org/api/option"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

const (
	firestoreEmulatorPort = "8080"
	testProjectID         = "test-project"
)

type firestoreEmulator struct {
	container testcontainers.Container
	host      string
}

func isPodman() bool {
	cmd := exec.Command("docker", "info", "--format", "{{.Host.RemoteSocket.Path}}")

	output, err := cmd.Output()
	if err != nil {
		checkCmd := exec.Command("docker", "network", "inspect", "podman")
		return checkCmd.Run() == nil
	}

	return strings.Contains(string(output), "podman")
}

func startEmulator(ctx context.Context, t *testing.T) *firestoreEmulator {
	t.Helper()

	req := testcontainers.ContainerRequest{
		Image:        "gcr.io/google.com/cloudsdktool/cloud-sdk:emulators",
		ExposedPorts: []string{firestoreEmulatorPort + "/tcp"},
		Cmd: []string{
			"gcloud", "emulators", "firestore", "start",
			"--host-port=0.0.0.0:" + firestoreEmulatorPort,
		},
		WaitingFor: wait.ForLog("Dev App Server is now running"),
	}

	genericReq := testcontainers.GenericContainerRequest{
		ContainerRequest: req,
		Started:          true,
	}

	if isPodman() {
		genericReq.ProviderType = testcontainers.ProviderPodman
	}

	container, err := testcontainers.GenericContainer(ctx, genericReq)
	if err != nil {
		t.Fatalf("Failed to start firestore emulator container: %v", err)
	}

	mappedPort, err := container.MappedPort(ctx, firestoreEmulatorPort)
	if err != nil {
		_ = container.Terminate(ctx)
		t.Fatalf("Failed to get mapped port: %v", err)
	}

	hostIP, err := container.Host(ctx)
	if err != nil {
		_ = container.Terminate(ctx)
		t.Fatalf("Failed to get host: %v", err)
	}

	host := fmt.Sprintf("%s:%s", hostIP, mappedPort.Port())

	emu := &firestoreEmulator{container: container, host: host}

	t.Cleanup(func() {
		os.Unsetenv("FIRESTORE_EMULATOR_HOST")
		_ = container.Terminate(context.Background())
	})

	return emu
}

func (e *firestoreEmulator) newClient(ctx context.Context, t *testing.T) *firestore.Client {
	t.Helper()

	client, err := firestore.NewClient(ctx, testProjectID,
		option.WithEndpoint(e.host),
		option.WithoutAuthentication(),
		option.WithGRPCDialOption(grpc.WithTransportCredentials(insecure.NewCredentials())),
	)
	if err != nil {
		t.Fatalf("Failed to create emulator client: %v", err)
	}

	return client
}

type typeResult struct {
	key      string
	typeName string
	isNative bool
}

func runAggregationTypeCheck(t *testing.T, label string, client *firestore.Client) []typeResult {
	t.Helper()
	ctx := context.Background()
	col := client.Collection("test-items")

	// Seed data
	docs := []map[string]any{
		{"name": "a", "active": true, "weight": 3.5, "qty": 10},
		{"name": "b", "active": true, "weight": 7.2, "qty": 20},
		{"name": "c", "active": false, "weight": 1.1, "qty": 5},
	}
	for i, doc := range docs {
		if _, err := col.Doc(fmt.Sprintf("doc-%d", i+1)).Set(ctx, doc); err != nil {
			t.Fatalf("[%s] Failed to seed doc-%d: %v", label, i+1, err)
		}
	}
	t.Cleanup(func() {
		for i := range docs {
			col.Doc(fmt.Sprintf("doc-%d", i+1)).Delete(ctx)
		}
	})

	// Regular read — baseline for comparison
	snap, err := col.Doc("doc-1").Get(ctx)
	if err != nil {
		t.Fatalf("[%s] Failed to read doc: %v", label, err)
	}
	data := snap.Data()
	t.Logf("[%s] Regular read types:", label)
	for k, v := range data {
		t.Logf("  %s: %T = %v", k, v, v)
	}

	// Aggregation: COUNT + SUM + AVG
	allDocs := col.Limit(100)
	results, err := allDocs.NewAggregationQuery().
		WithCount("count").
		WithSum("weight", "weight_sum").
		WithAvg("weight", "weight_avg").
		Get(ctx)
	if err != nil {
		t.Fatalf("[%s] Aggregation query failed: %v", label, err)
	}

	var out []typeResult
	t.Logf("[%s] Aggregation result types:", label)
	for k, v := range results {
		typeName := fmt.Sprintf("%T", v)
		_, isProto := v.(*firestorepb.Value)
		native := !isProto
		t.Logf("  %s: type=%s  value=%v  native=%v", k, typeName, v, native)
		out = append(out, typeResult{key: k, typeName: typeName, isNative: native})
	}

	return out
}

func TestAggregationTypes_Emulator(t *testing.T) {
	ctx := context.Background()

	emu := startEmulator(ctx, t)
	client := emu.newClient(ctx, t)
	defer client.Close()

	results := runAggregationTypeCheck(t, "EMULATOR", client)

	for _, r := range results {
		if !r.isNative {
			t.Errorf("EMULATOR %s: got proto type %s, want native Go type (int64/float64)", r.key, r.typeName)
		}
	}
}

func TestAggregationTypes_Production(t *testing.T) {
	projectID := os.Getenv("GCP_PROJECT")
	database := os.Getenv("FIRESTORE_DATABASE")
	if projectID == "" || database == "" {
		t.Skip("Skipping: set GCP_PROJECT and FIRESTORE_DATABASE")
	}

	os.Unsetenv("FIRESTORE_EMULATOR_HOST")

	ctx := context.Background()
	client, err := firestore.NewClientWithDatabase(ctx, projectID, database)
	if err != nil {
		t.Fatalf("Failed to create production client: %v", err)
	}
	defer client.Close()

	results := runAggregationTypeCheck(t, "PRODUCTION", client)

	for _, r := range results {
		if !r.isNative {
			t.Errorf("PRODUCTION %s: got proto type %s, want native Go type (int64/float64)", r.key, r.typeName)
		}
	}
}

func TestAggregationTypes_Comparison(t *testing.T) {
	projectID := os.Getenv("GCP_PROJECT")
	database := os.Getenv("FIRESTORE_DATABASE")
	if projectID == "" || database == "" {
		t.Skip("Skipping: set GCP_PROJECT and FIRESTORE_DATABASE")
	}

	ctx := context.Background()

	// Emulator
	emu := startEmulator(ctx, t)
	emulatorClient := emu.newClient(ctx, t)
	defer emulatorClient.Close()

	emulatorResults := runAggregationTypeCheck(t, "EMULATOR", emulatorClient)

	// Production — must not have emulator env set
	os.Unsetenv("FIRESTORE_EMULATOR_HOST")
	prodClient, err := firestore.NewClientWithDatabase(ctx, projectID, database)
	if err != nil {
		t.Fatalf("Failed to create production client: %v", err)
	}
	defer prodClient.Close()

	prodResults := runAggregationTypeCheck(t, "PRODUCTION", prodClient)

	// Compare
	emulatorMap := make(map[string]string)
	for _, r := range emulatorResults {
		emulatorMap[r.key] = r.typeName
	}
	prodMap := make(map[string]string)
	for _, r := range prodResults {
		prodMap[r.key] = r.typeName
	}

	allKeys := map[string]bool{}
	for k := range emulatorMap {
		allKeys[k] = true
	}
	for k := range prodMap {
		allKeys[k] = true
	}

	t.Log("\n=== Type Comparison ===")
	for k := range allKeys {
		eType := emulatorMap[k]
		pType := prodMap[k]
		if eType != pType {
			t.Errorf("%s: DIFFERENT — emulator=%s  production=%s", k, eType, pType)
		} else {
			t.Logf("%s: SAME — both=%s", k, eType)
		}
	}
}
