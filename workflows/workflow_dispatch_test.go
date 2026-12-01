package workflows

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWorkflowDispatchAvailability(t *testing.T) {
	for _, tc := range []struct {
		yaml    string
		allowed bool
	}{
		{"on: workflow_dispatch", true},
		{"on: [push, workflow_dispatch]", true},
		{"on:\n  workflow_dispatch:", true},
		{"on:\n  workflow_dispatch:\n    inputs: {}", true},
		{"on: push", false},
		{"on: [push, pull_request]", false},
		{"on:\n  push:\n    branches: [main]", false},
		{"", false},
	} {
		t.Run(tc.yaml, func(t *testing.T) {
			_, err := parseWorkflowInputs([]byte(tc.yaml))
			if (err == nil) != tc.allowed {
				t.Fatalf("allowed=%v, error=%v", tc.allowed, err)
			}
		})
	}
}

func TestWorkflowInputValidation(t *testing.T) {
	for _, tc := range []struct {
		input WorkflowInput
		valid bool
	}{
		{WorkflowInput{Name: "required", Type: "string", Required: true, Default: "  "}, false},
		{WorkflowInput{Name: "flag", Type: "boolean", Required: true, Default: "false"}, true},
		{WorkflowInput{Name: "flag", Type: "boolean", Default: "yes"}, false},
		{WorkflowInput{Name: "env", Type: "choice", Options: []string{"prod", "dev"}, Default: "prod"}, true},
		{WorkflowInput{Name: "env", Type: "choice", Options: []string{"prod", "dev"}, Default: "stale"}, false},
		{WorkflowInput{Name: "count", Type: "number", Default: "2.5"}, true},
		{WorkflowInput{Name: "count", Type: "number", Default: "NaN"}, false},
		{WorkflowInput{Name: "count", Type: "number", Default: "+Inf"}, false},
		{WorkflowInput{Name: "count", Type: "number", Default: "two"}, false},
		{WorkflowInput{Name: "count", Type: "number", Default: "0x1p2"}, false},
	} {
		if err := ValidateInputs([]WorkflowInput{tc.input}); (err == nil) != tc.valid {
			t.Errorf("%+v: %v", tc.input, err)
		}
	}
}

func TestDispatchUsesConfiguredTokenAndPreservesValues(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Method != http.MethodPost || r.URL.Path != "/repos/o/r/actions/workflows/4/dispatches" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer configured-token" {
			t.Error("configured authentication was not used")
		}
		var body struct {
			Ref    string
			Inputs map[string]string
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body.Ref != "release" || body.Inputs["text"] != "  keep spaces  " {
			t.Errorf("body: %+v", body)
		}
		if value, ok := body.Inputs["empty"]; !ok || value != "" {
			t.Error("explicit empty input was lost")
		}
		if _, ok := body.Inputs["count"]; ok {
			t.Error("unset optional number was sent as an invalid empty string")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	svc := newWorkflowService(server.Client(), nil, server.URL)
	svc.resolveToken = func(target WorkflowTarget) (string, error) { return "configured-token", nil }
	target := WorkflowTarget{Platform: "github", Host: "github.com", Owner: "o", Repo: "r"}
	account, err := svc.Account(target)
	if err != nil || !account.Configured {
		t.Fatalf("account: %+v %v", account, err)
	}
	err = svc.Dispatch(target, 4, " release ", []WorkflowInput{{Name: "text", Default: "  keep spaces  "}, {Name: "empty", Default: ""}, {Name: "count", Type: "number"}})
	if err != nil {
		t.Fatal(err)
	}
	if err = svc.Dispatch(target, 4, "release", []WorkflowInput{{Name: "required", Required: true}}); err == nil {
		t.Fatal("missing input was submitted")
	}
	if requests != 1 {
		t.Fatalf("requests = %d", requests)
	}
	svc.resolveToken = func(WorkflowTarget) (string, error) { return "", errors.New("credential unavailable") }
	if _, err = svc.Account(target); err == nil {
		t.Fatal("credential error was hidden")
	}
}
