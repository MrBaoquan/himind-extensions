package main

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/MrBaoquan/himind-extensions/internal/productfeedback"
)

const svnHelpRoot = "https://himind.andcrane.com/help/exhibit-svn/"

func isSVNSupport(product string) bool {
	switch strings.ToLower(strings.Join(strings.Fields(product), "")) {
	case "himindsvn", "展项svn":
		return true
	default:
		return false
	}
}

// These excerpts mirror the public exhibit SVN help. Project-specific rules
// still come from the evidence registered for the current conversation.
func svnSupportArticles(product string) []supportArticle {
	return []supportArticle{
		{Product: product, Title: "创建展项仓库", URL: svnHelpRoot + "exhibit-repository.html",
			Text: "项目级 SVN 仓库就绪后，打开网页项目详情的展项页，在目标行点击创建展项仓库。已有展项直接使用。新建模板时选择工程引擎和对应模板，已有工程可按情况选择复制或关联。文档未规定平面资源统一选 Unity 或 UE，也未规定各项目的建库负责人。"},
		{Product: product, Title: "日常更新与提交", URL: svnHelpRoot + "daily.html",
			Text: "工程已检出或关联后，在本机展项工程目录中使用 TortoiseSVN。开始前先 SVN Update；完成修改后通过 SVN Commit 检查并勾选要提交的文件，写明修改内容后提交。项目交接和群通知规则由项目确认。"},
		{Product: product, Title: "展项 SVN 常见问题", URL: svnHelpRoot + "troubleshooting.html",
			Text: "无法创建展项仓库时检查项目仓库是否就绪，未就绪联系项目负责人。检出不可用时检查工作台 Agent 是否就绪、个人 SVN 账号是否可用。凭据或服务错误可在 Agent 的 SVN 账号页测试；服务不可达时检查公司网络或 VPN。联系项目负责人时提供展项名称、操作步骤和错误提示。"},
	}
}

type svnDiagnosticEvidence struct {
	Kind   string `json:"kind"`
	Status string `json:"status"`
	Fact   string `json:"fact"`
	Source string `json:"source"`
	Next   string `json:"next,omitempty"`
}

type svnDiagnosticRequest struct {
	ProjectID    string `json:"project_id"`
	WorkspaceID  string `json:"workspace_id"`
	Revision     string `json:"revision"`
	Exhibit      string `json:"exhibit"`
	Notification string `json:"notification"`
	Binding      string `json:"binding"`
	TargetGroup  string `json:"target_group"`
	FeedbackID   string `json:"feedback_id"`
}

type svnDiagnostic struct {
	ProjectID  string                   `json:"project_id,omitempty"`
	Project    string                   `json:"project,omitempty"`
	Exhibit    string                   `json:"exhibit,omitempty"`
	Revision   string                   `json:"revision,omitempty"`
	Checks     []svnDiagnosticEvidence  `json:"checks"`
	FeedbackID string                   `json:"feedback_id,omitempty"`
	WorkItemID string                   `json:"work_item_id,omitempty"`
	Source     *productfeedback.Message `json:"source,omitempty"`
}

var svnRevision = regexp.MustCompile(`(?i)^r?([1-9][0-9]{0,17})$`)

func diagnoseSVN(root string, in svnDiagnosticRequest) (svnDiagnostic, error) {
	result := svnDiagnostic{ProjectID: strings.TrimSpace(in.ProjectID), Exhibit: clipFeedbackText(strings.TrimSpace(in.Exhibit), 120)}
	if in.FeedbackID != "" {
		file, err := readWorkItems(root)
		if err != nil {
			return result, err
		}
		msg, ok := file.Feedback.Messages[in.FeedbackID]
		if !ok || file.Feedback.Origins[in.FeedbackID].Private {
			return result, errors.New("请选择可用于诊断的群消息")
		}
		result.FeedbackID, result.Source = in.FeedbackID, &msg
		for _, item := range file.Items {
			if slices.Contains(item.FeedbackIDs, in.FeedbackID) {
				result.WorkItemID = item.ID
				break
			}
		}
		if result.ProjectID == "" {
			result.ProjectID = file.Feedback.Sources[msg.ConversationID].ProjectID
		}
	}
	if raw := strings.TrimSpace(in.Revision); raw != "" {
		match := svnRevision.FindStringSubmatch(raw)
		if match == nil {
			return result, errors.New("请填写提交结果中的 SVN 修订号，例如 r297")
		}
		result.Revision = match[1]
	}
	local := svnDiagnosticEvidence{Kind: "revision", Status: "missing", Fact: "待核查 SVN 修订",
		Source: "SVN 提交结果或已登记的本机工作副本", Next: "提供 SVN Commit 成功窗口中的修订号，或选择这次提交所在的登记目录。"}
	if result.Revision != "" {
		local.Fact = "提供了修订 r" + result.Revision + "，待核对仓库记录"
		local.Source = "用户填写的修订号"
	}
	if result.ProjectID != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		snapshot, err := loadAgentWorkspace(ctx)
		if err != nil {
			return result, errors.New("暂时读不到 Agent 项目登记，请刷新后重试")
		}
		project, err := feedbackProject(snapshot, result.ProjectID)
		if err != nil {
			return result, err
		}
		result.Project = project.Name
		if in.WorkspaceID != "" {
			bindings := feedbackWorkspaces(snapshot, result.ProjectID)
			index := slices.IndexFunc(bindings, func(binding agentWorkspaceBinding) bool { return binding.ID == in.WorkspaceID })
			if index < 0 {
				return result, errors.New("请选择该项目的有效登记目录")
			}
			local = readLocalSVNRevision(ctx, bindings[index].Path, result.Revision)
		}
	} else if in.WorkspaceID != "" {
		return result, errors.New("请先选择登记目录所属的项目")
	}
	notification := svnDiagnosticEvidence{Kind: "notification", Status: "missing", Fact: "待核查 HiMind 通知记录",
		Source: "HiMind 网页的展项提交记录及通知投递记录", Next: "在目标展项按修订号核对提交记录和通知状态。只有排队记录时，请管理员核对同次投递回执。"}
	switch in.Notification {
	case "", "unknown":
	case "not_found", "queued", "not_key", "policy_disabled", "not_configured", "failed", "delivered":
		if result.Revision == "" || result.Exhibit == "" {
			return result, errors.New("填写已核查的通知状态时，请同时提供展项和对应修订号")
		}
		notification.Status, notification.Source = "reported", "人工核对的 HiMind 网页记录"
		switch in.Notification {
		case "not_found":
			notification.Fact, notification.Next = "该次查询未找到 r"+result.Revision+" 的提交事件", "请项目负责人核对仓库和展项归属，确认查询覆盖该修订。若仍缺失，请管理员查提交钩子和事件入库。"
		case "queued":
			notification.Fact = "r" + result.Revision + " 已排队，送达待核对"
		case "not_key":
			notification.Fact, notification.Next = "r"+result.Revision+" 被关键提交规则过滤", "请项目负责人核对提交说明中的 @ 人员及对应员工身份。"
		case "policy_disabled":
			notification.Fact, notification.Next = "记录显示当次通知已关闭", "请项目负责人确认当时生效的通知范围。"
		case "not_configured":
			notification.Fact, notification.Next = "记录显示当次未配置可投递目标", "请项目负责人核对当时的接收群及绑定状态。"
		case "failed":
			notification.Fact, notification.Next = "记录显示当次投递失败", "请通知管理员核对该修订的投递回执及失败原因。"
		case "delivered":
			notification.Fact, notification.Next = "人工核对到该次投递回执", "核对回执目标群与用户实际查看的群是否一致。"
		}
	default:
		return result, errors.New("请选择已核对的通知状态")
	}
	binding := svnDiagnosticEvidence{Kind: "binding", Status: "missing", Fact: "待核查钉钉通知目标",
		Source: "HiMind 网页 → 项目设置 → 提交通知", Next: "请项目负责人核对接收群名称、绑定状态和通知范围。工作台的收件来源只供比对。"}
	switch in.Binding {
	case "", "unknown":
	case "enabled", "paused", "unbound":
		binding.Status, binding.Source = "reported", "人工核对的项目设置"
		switch in.Binding {
		case "enabled", "paused":
			group := clipFeedbackText(strings.TrimSpace(in.TargetGroup), 120)
			if group == "" {
				return result, errors.New("请填写项目设置中核对到的接收群名称")
			}
			if in.Binding == "enabled" {
				binding.Fact = "当前接收群已绑定：" + group
			} else {
				binding.Fact = "当前接收群绑定已暂停：" + group
			}
		case "unbound":
			binding.Fact = "当前项目未绑定钉钉接收群"
		}
		binding.Next = "当前绑定仅说明现在的配置。由项目负责人核对提交发生时的群绑定和通知范围。"
	default:
		return result, errors.New("请选择已核对的接收群绑定状态")
	}
	result.Checks = []svnDiagnosticEvidence{local, notification, binding}
	return result, nil
}

func readLocalSVNRevision(ctx context.Context, path, reported string) svnDiagnosticEvidence {
	result := svnDiagnosticEvidence{Kind: "revision", Status: "unavailable", Fact: "无法读取本机 SVN 工作副本",
		Source: "选中的 Agent 登记目录", Next: "确认所选目录为该展项的 SVN 工作副本，并核对 SVN 命令行工具。"}
	// A local path with no peg revision makes svn info a working-copy lookup.
	cli, err := exec.LookPath("svn")
	if err != nil {
		cli = filepath.Join(os.Getenv("ProgramFiles"), "TortoiseSVN", "bin", "svn.exe")
		if !filepath.IsAbs(cli) {
			return result
		}
	}
	cmd := exec.CommandContext(ctx, cli, "info", "--xml", "--non-interactive", "--", filepath.Clean(path)+"@")
	output, err := cmd.Output()
	if err != nil {
		return result
	}
	var info struct {
		Entry struct {
			Commit struct {
				Revision int64 `xml:"revision,attr"`
			} `xml:"commit"`
		} `xml:"entry"`
	}
	if err := xml.Unmarshal(output, &info); err != nil || info.Entry.Commit.Revision <= 0 {
		return result
	}
	revision := strconv.FormatInt(info.Entry.Commit.Revision, 10)
	result.Status = "local"
	result.Fact = "工作副本目录最近变更修订 r" + revision
	if reported != "" {
		result.Fact += "，报障提到 r" + reported
	}
	result.Next = "用提交结果或展项提交记录确认本次提交修订，再核查通知。"
	return result
}

func (result svnDiagnostic) followUpNotes() string {
	lines := []string{"问题：SVN 提交后钉钉未收到通知。"}
	if result.Exhibit != "" {
		lines = append(lines, "展项："+result.Exhibit)
	}
	if result.Revision != "" {
		lines = append(lines, "报障修订：r"+result.Revision)
	}
	for _, check := range result.Checks {
		lines = append(lines, fmt.Sprintf("• %s（%s）\n  下一步：%s", check.Fact, check.Source, check.Next))
	}
	return strings.Join(lines, "\n")
}

func previewSVNReply(question, projectFacts string) (supportReply, error) {
	question, projectFacts = strings.TrimSpace(question), strings.TrimSpace(projectFacts)
	if question == "" || len([]rune(question)) > 1500 || len([]rune(projectFacts)) > 3000 {
		return supportReply{}, errors.New("请填写 1 至 1500 字的问题，项目流程依据最多 3000 字")
	}
	source := feedbackSource{Product: "HiMind SVN"}
	if projectFacts == "" {
		return draftSupportReply(source, question, nil, streamFeedbackActions{ProductAnswer: true}), nil
	}
	project := supportArticle{Title: "本次提供的项目流程确认", Product: source.Product, Text: projectFacts}
	articles, _ := matchingSupportArticles(source, question, svnSupportArticles(source.Product))
	body := "按已确认的项目流程，" + clipFeedbackText(projectFacts, 1200)
	if len(articles) > 2 {
		articles = articles[:2]
	}
	references := append([]supportArticle{project}, articles...)
	return supportReply{State: "draft", Text: body, References: references,
		ReviewReason: "请按原问题核对草稿。未在项目流程中确认的仓库职责、权限、引擎、交接和通知规则交由项目负责人确认。"}, nil
}

func saveSVNFollowUp(root string, in feedbackInput) (any, error) {
	if in.SVN == nil {
		return nil, errors.New("请先填写 SVN 诊断信息")
	}
	// Creating a follow-up is explicit. Re-read the evidence behind the draft.
	result, err := diagnoseSVN(root, *in.SVN)
	if err != nil {
		return nil, err
	}
	if result.WorkItemID != "" {
		return attachSVNDiagnosis(root, result.WorkItemID, result.followUpNotes())
	}
	title := "核查 SVN 提交后的钉钉通知"
	if result.Exhibit != "" {
		title += " · " + result.Exhibit
	}
	if result.Revision != "" {
		title += " r" + result.Revision
	}
	if result.FeedbackID != "" {
		return confirmFeedback(root, feedbackInput{FeedbackIDs: []string{result.FeedbackID}, ProjectID: result.ProjectID,
			Title: title, SVNDiagnosis: result.followUpNotes(), Priority: "P2", Kind: "follow_up"})
	}
	key := strings.Join([]string{result.ProjectID, result.Exhibit, result.Revision}, "|")
	// Repeated clicks on the same identifiable report preserve edits and status.
	id := ""
	if result.ProjectID != "" && result.Exhibit != "" && result.Revision != "" {
		id = "wi-svn-" + shortHash(key)
	}
	return createSVNFollowUp(root, id, result.ProjectID, title, result.followUpNotes())
}

func attachSVNDiagnosis(root, id, diagnosis string) (any, error) {
	unlock, err := lockRoot(root)
	if err != nil {
		return nil, err
	}
	defer unlock()
	file, err := readWorkItems(root)
	if err != nil {
		return nil, err
	}
	for i := range file.Items {
		item := &file.Items[i]
		if item.ID == id {
			if item.SVNDiagnosis == diagnosis {
				return *item, nil
			}
			item.SVNDiagnosis = diagnosis
			return *item, writeWorkItems(root, file)
		}
	}
	return nil, errors.New("找不到诊断关联的工作项")
}

func createSVNFollowUp(root, id, projectID, title, diagnosis string) (any, error) {
	unlock, err := lockRoot(root)
	if err != nil {
		return nil, err
	}
	defer unlock()
	file, err := readWorkItems(root)
	if err != nil {
		return nil, err
	}
	var projects projectsFile
	if projectID != "" {
		projects, err = readProjects(root)
		if err != nil {
			return nil, err
		}
	}
	item, err := normalizeWorkItem(root, &projects, workItem{ID: id, ProjectID: projectID, Title: title,
		SVNDiagnosis: diagnosis, Source: "manual"}, time.Now().Format(time.RFC3339))
	if err != nil {
		return nil, err
	}
	for i, existing := range file.Items {
		if existing.ID == item.ID {
			if existing.SVNDiagnosis == diagnosis {
				return existing, nil
			}
			existing.SVNDiagnosis = diagnosis
			file.Items[i] = existing
			return existing, writeWorkItems(root, file)
		}
	}
	file.Items = append(file.Items, item)
	return item, writeWorkItems(root, file)
}
