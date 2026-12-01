package taskruntime

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Gizzahub/taskchain-task-manager/internal/githistory"
	"github.com/Gizzahub/taskchain-task-manager/internal/integrationqueue"
	"gopkg.in/yaml.v3"
)

// HandoffPlan captures a read-only observation for a later authorization.
// An applying operation must revalidate every field under its own authority
// and mutation lock. This value does not grant or transfer any permission.
type HandoffPlan struct {
	SchemaVersion      int                         `json:"schemaVersion"`
	RepositoryID       string                      `json:"repositoryId"`
	Generation         integrationqueue.Generation `json:"generation"`
	Successor          Owner                       `json:"successor"`
	Checkpoint         string                      `json:"checkpoint"`
	RevalidateRequired bool                        `json:"revalidateRequired"`
}

// PlanHandoff observes an execution and its checkpoint without changing either.
func (s *Service) PlanHandoff(ctx context.Context, task string, successor Owner, expectedCheckpoint string) (HandoffPlan, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var empty HandoffPlan
	if task == "" || NormalizeIdentity(task) != task {
		return empty, fmt.Errorf("task must be a canonical identity")
	}
	if !successor.Valid() || NormalizeIdentity(successor.Actor) != successor.Actor ||
		NormalizeIdentity(successor.Host) != successor.Host ||
		(successor.Kind != "agent" && successor.Kind != "human") {
		return empty, fmt.Errorf("successor must be a canonical owner")
	}
	if !validOID(expectedCheckpoint) || strings.ToLower(expectedCheckpoint) != expectedCheckpoint {
		return empty, fmt.Errorf("checkpoint must be a full lowercase commit identity")
	}
	if err := checkHandoffGitEnvironment(); err != nil {
		return empty, err
	}
	primary, err := s.repositoryIdentity(ctx, s.root)
	if err != nil {
		return empty, err
	}
	if primary.gitDir != primary.commonDir {
		return empty, fmt.Errorf("handoff planning requires the primary checkout")
	}
	repositoryID, err := s.handoffRepositoryID(ctx, primary.root)
	if err != nil {
		return empty, err
	}
	store := newStateStore(primary.commonDir)
	if store.lockBlocks(s.now()) {
		return empty, fmt.Errorf("task runtime mutation is in progress or unresolved")
	}
	executions, err := store.load()
	if err != nil {
		return empty, err
	}
	receipts, err := store.latestReceipts()
	if err != nil {
		return empty, err
	}
	var execution Execution
	found := false
	for _, candidate := range executions {
		if candidate.Task == task {
			if found {
				return empty, fmt.Errorf("multiple executions name task %q", task)
			}
			execution, found = candidate, true
		}
	}
	if !found {
		return empty, fmt.Errorf("task execution was not found")
	}
	if execution.Owner == successor {
		return empty, fmt.Errorf("successor must differ from the recorded owner")
	}
	if !execution.Owner.Valid() || NormalizeIdentity(execution.Owner.Actor) != execution.Owner.Actor ||
		NormalizeIdentity(execution.Owner.Host) != execution.Owner.Host ||
		(execution.Owner.Kind != "agent" && execution.Owner.Kind != "human") ||
		!ValidType(execution.Type) || execution.Source == "" || execution.StartedAt.IsZero() ||
		EffectivePurpose(execution.Purpose) != PurposeDelivery ||
		ValidatePurposeBranch(execution.Purpose, execution.Branch) != nil {
		return empty, fmt.Errorf("execution identity or delivery purpose is invalid")
	}
	receipt, ok := receipts[task]
	if !ok || !receiptBindsExecution(execution, receipt) {
		return empty, fmt.Errorf("latest receipt does not bind the execution")
	}
	if TerminalStatus(receipt.Status) || receipt.Status == StatusFinishing || isPartialCleanupReceipt(execution, receipt) || receipt.RequestID != "" {
		return empty, fmt.Errorf("execution has a terminal, finishing or unresolved outcome")
	}
	rawInventory, err := s.canonicalGit(ctx, primary.root, "--no-pager", "--no-replace-objects", "--no-lazy-fetch", "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return empty, err
	}
	inventory, err := githistory.ParseWorktreeInventory(rawInventory)
	if err != nil {
		return empty, fmt.Errorf("read worktree inventory: %w", err)
	}
	ref := "refs/heads/" + execution.Branch
	found = false
	for _, worktree := range inventory {
		if worktree.Branch == ref {
			if found || worktree.Path != execution.Worktree || worktree.Detached || worktree.Bare ||
				worktree.Prunable || worktree.HEAD != expectedCheckpoint {
				return empty, fmt.Errorf("worktree inventory does not match the recorded execution and checkpoint")
			}
			found = true
		}
	}
	if !found {
		return empty, fmt.Errorf("recorded branch has no matching worktree")
	}
	checkout, err := s.repositoryIdentity(ctx, execution.Worktree)
	if err != nil || checkout.root != execution.Worktree || !os.SameFile(primary.commonInfo, checkout.commonInfo) {
		return empty, fmt.Errorf("cannot bind the recorded worktree to the repository")
	}
	attached, err := s.canonicalGit(ctx, checkout.root, "--no-pager", "symbolic-ref", "--quiet", "HEAD")
	if err != nil || strings.TrimSuffix(string(attached), "\n") != ref {
		return empty, fmt.Errorf("worktree is not attached to the recorded branch")
	}
	head, err := s.canonicalGit(ctx, checkout.root, "--no-pager", "--no-replace-objects", "--no-lazy-fetch", "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil || strings.TrimSuffix(string(head), "\n") != expectedCheckpoint {
		return empty, fmt.Errorf("cannot verify the exact checkpoint in the recorded worktree")
	}
	if store.lockBlocks(s.now()) {
		return empty, fmt.Errorf("task runtime mutation started during handoff planning")
	}
	return HandoffPlan{
		SchemaVersion: 1, RepositoryID: repositoryID,
		Generation: integrationqueue.Generation{
			Task: execution.Task, Type: execution.Type, Purpose: string(EffectivePurpose(execution.Purpose)),
			Source: execution.Source, Branch: execution.Branch, Worktree: execution.Worktree,
			Owner:     integrationqueue.Owner{Actor: execution.Owner.Actor, Host: execution.Owner.Host, Kind: execution.Owner.Kind},
			StartedAt: execution.StartedAt.UTC(),
		},
		Successor: successor, Checkpoint: expectedCheckpoint, RevalidateRequired: true,
	}, nil
}

// handoffRepositoryID reads only identity from the committed declaration.
// Layout and writer policy are the applying authority's responsibility.
func (s *Service) handoffRepositoryID(ctx context.Context, root string) (string, error) {
	head, err := s.canonicalGit(ctx, root, "--no-pager", "--no-replace-objects", "--no-lazy-fetch", "rev-parse", "--verify", "HEAD^{commit}")
	commit := strings.TrimSuffix(string(head), "\n")
	if err != nil || !validOID(commit) {
		return "", fmt.Errorf("cannot resolve the primary checkout commit")
	}
	object := commit + ":" + ConfigFile
	size, err := s.canonicalGit(ctx, root, "--no-pager", "--no-replace-objects", "--no-lazy-fetch", "cat-file", "-s", object)
	length, parseErr := strconv.Atoi(strings.TrimSuffix(string(size), "\n"))
	if err != nil || parseErr != nil || length <= 0 || length > canonicalConfigMaxBytes {
		return "", fmt.Errorf("committed runtime declaration is missing or outside the size limit")
	}
	data, err := s.canonicalGit(ctx, root, "--no-pager", "--no-replace-objects", "--no-lazy-fetch", "cat-file", "blob", object)
	if err != nil || len(data) != length || !utf8.Valid(data) {
		return "", fmt.Errorf("cannot read the committed runtime declaration")
	}
	return decodeHandoffRepositoryID(data)
}

func decodeHandoffRepositoryID(data []byte) (string, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var doc, extra yaml.Node
	if err := decoder.Decode(&doc); err != nil || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode ||
		canonicalYAMLTree(doc.Content[0], 0) != nil || decoder.Decode(&extra) != io.EOF {
		return "", fmt.Errorf("invalid committed runtime declaration")
	}
	var repositoryID string
	var version int
	fields := doc.Content[0].Content
	for i := 0; i < len(fields); i += 2 {
		value := fields[i+1]
		switch fields[i].Value {
		case "repository-id":
			if value.Kind == yaml.ScalarNode && value.Tag == "!!str" {
				repositoryID = value.Value
			}
		case "schema-version":
			if value.Kind == yaml.ScalarNode && value.Tag == "!!int" {
				version, _ = strconv.Atoi(value.Value)
			}
		}
	}
	if version < 1 || version > 6 || repositoryID == "" || NormalizeIdentity(repositoryID) != repositoryID {
		return "", fmt.Errorf("unsupported runtime declaration version or repository identity")
	}
	return repositoryID, nil
}

func checkHandoffGitEnvironment() error {
	for _, entry := range os.Environ() {
		key, value, _ := strings.Cut(entry, "=")
		if value == "" {
			continue
		}
		if strings.HasPrefix(key, "GIT_TRACE") {
			return fmt.Errorf("handoff planning refuses Git trace overrides")
		}
		switch key {
		case "GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY",
			"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_CONFIG", "GIT_CONFIG_COUNT", "GIT_CONFIG_PARAMETERS",
			"GIT_CONFIG_SYSTEM", "GIT_CONFIG_GLOBAL", "GIT_EXEC_PATH", "GIT_NAMESPACE",
			"GIT_GRAFT_FILE", "GIT_REPLACE_REF_BASE", "GIT_SHALLOW_FILE":
			return fmt.Errorf("handoff planning refuses Git override %s", key)
		}
	}
	return nil
}
