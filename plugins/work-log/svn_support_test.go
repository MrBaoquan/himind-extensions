package main

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MrBaoquan/himind-extensions/internal/productfeedback"
)

func TestSVNSupportDraftUsesProjectFactsAndIdentifiesGaps(t *testing.T) {
	materialBroker(t, func(capability string, input map[string]any) (any, int) {
		if capability != "media.text.generate" || !strings.Contains(input["prompt"].(string), "设计侧在网页建展项仓库") {
			t.Errorf("project evidence did not reach the reply path: %v", input)
		}
		return map[string]any{"text": `{"state":"draft","answer":"设计侧在网页建展项仓库，制作并提交资源。无需填项目表，提交沿用原方式。","reason":"项目仓库由谁建、平面用 Unity 或 UE、提交后怎样交接和通知，需向项目负责人确认。","citations":[1]}`}, 200
	})
	draft, err := previewSVNReply("需要填项目表吗？谁建项目和展项仓库？平面资源是 Unity 还是 UE？提交后怎么交接和通知？",
		"12 月 3 日群内确认：设计侧在网页建展项仓库，制作并提交资源。无需填写项目表，提交流程沿用原方式。")
	if err != nil || draft.State != "draft" || !strings.Contains(draft.Text, "无需填项目表") ||
		!strings.Contains(draft.ReviewReason, "Unity 或 UE") || len(draft.References) != 1 ||
		draft.References[0].Title != "本次提供的项目流程确认" {
		t.Fatalf("expected draft with explicit gaps and source: %+v, %v", draft, err)
	}
}

func TestSVNNotificationDiagnosisPreservesSourcesAndFollowUp(t *testing.T) {
	withAgentProjects(t, "演示项目")
	root := t.TempDir()
	group := "fixture-svn-group"
	message := productfeedback.Message{Platform: "dingtalk", OrganizationID: "org", AccountID: "account",
		ConversationID: group, MessageID: "message-1", Kind: "requirement", Title: "SVN 提交后钉钉没通知", Text: "SVN 提交后钉钉没通知"}
	if _, err := saveFeedbackSource(root, feedbackSource{ConversationID: group, Mode: "project"}); err != nil {
		t.Fatal(err)
	}
	if _, err := storeFeedbackBatch(root, group, productfeedback.Response{OrganizationID: "org", AccountID: "account", Messages: []productfeedback.Message{message}}); err != nil {
		t.Fatal(err)
	}
	in := svnDiagnosticRequest{FeedbackID: message.Key(), Exhibit: "演示展项", Revision: "r297", Notification: "queued", Binding: "enabled", TargetGroup: "演示群"}
	result, err := diagnoseSVN(root, in)
	if err != nil || len(result.Checks) != 3 || result.Checks[0].Status != "missing" ||
		!strings.Contains(result.Checks[1].Fact, "送达待核对") || !strings.Contains(result.Checks[2].Fact, "演示群") {
		t.Fatalf("bad diagnostic result: %+v, %v", result, err)
	}
	invalid := in
	invalid.Revision = ""
	if _, err := diagnoseSVN(root, invalid); err == nil {
		t.Fatal("notification status was accepted without a revision")
	}
	created, err := saveSVNFollowUp(root, feedbackInput{SVN: &in})
	if err != nil {
		t.Fatal(err)
	}
	item := created.(workItem)
	if !strings.Contains(item.SVNDiagnosis, "已排队") || len(item.FeedbackIDs) != 1 {
		t.Fatalf("follow-up lost the diagnosis or original message: %+v", item)
	}
	if _, err := workItemUpdateCap(input{LogRoot: root, WorkItemID: item.ID, Patch: map[string]any{
		"status": "waiting", "waiting_on": "通知管理员", "waiting_for": "投递回执",
	}}); err != nil {
		t.Fatal(err)
	}
	in.Notification = "failed"
	updated, err := saveSVNFollowUp(root, feedbackInput{SVN: &in})
	if err != nil {
		t.Fatal(err)
	}
	next := updated.(workItem)
	if next.ID != item.ID || next.Status != "waiting" || !strings.Contains(next.SVNDiagnosis, "投递失败") || len(next.FeedbackIDs) != 1 {
		t.Fatalf("diagnosis refresh changed item identity, state or provenance: %+v", next)
	}
	handoff := buildFeedbackHandoff(feedbackInbox{Messages: map[string]productfeedback.Message{message.Key(): message}},
		next, feedbackInput{}, "project")
	if !strings.Contains(handoff.Draft, "投递失败") || len(handoff.MessageRefs) != 1 {
		t.Fatalf("handoff lost evidence: %+v", handoff)
	}
}

func TestSVNDiagnosticReadsRealLocalWorkingCopy(t *testing.T) {
	for _, name := range []string{"svn", "svnadmin"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skipf("missing %s", name)
		}
	}
	root := t.TempDir()
	repository := filepath.Join(root, "repo")
	copyPath := filepath.Join(root, "work@copy")
	for _, cmd := range []*exec.Cmd{
		exec.Command("svnadmin", "create", repository),
		exec.Command("svn", "mkdir", "-m", "initialize", localSVNTestURL(repository)+"/exhibit"),
		exec.Command("svn", "checkout", localSVNTestURL(repository)+"/exhibit", copyPath),
	} {
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", cmd.Path, err, out)
		}
	}
	evidence := readLocalSVNRevision(context.Background(), copyPath, "297")
	if evidence.Status != "local" || !strings.Contains(evidence.Fact, "修订 r1，报障提到 r297") {
		t.Fatalf("wrong SVN revision provenance: %+v", evidence)
	}
}

func localSVNTestURL(path string) string {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return "file://" + strings.ReplaceAll(path, " ", "%20")
}
