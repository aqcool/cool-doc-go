package cooldoc

import "strings"

type officeCommentAuthor struct {
	ID         string
	Name       string
	Initials   string
	UserID     string
	ProviderID string
}

// officeCommentMention 保存 threaded comment 内一次 @ 提及的人员与字符范围。
type officeCommentMention struct {
	PersonID  string `json:"person_id"`
	MentionID string `json:"mention_id"`
	Start     int64  `json:"start"`
	Length    int64  `json:"length"`
}

// officeCommentData 是三种 Office 后端共享的批注元数据中间表示。
type officeCommentData struct {
	ID         string
	ParentID   string
	Author     officeCommentAuthor
	Created    string
	Status     string
	Resolved   *bool
	Cell       string
	Mentions   []officeCommentMention
	AssignedTo []string
	StartDate  string
	DueDate    string
	Completion string
	Title      string
}

// officeResolvedStatus 把 Office 状态字符串归一化为布尔值；未知状态不输出。
func officeResolvedStatus(status string) *bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "resolved", "closed", "done", "1", "true", "on":
		value := true
		return &value
	case "active", "open", "0", "false", "off":
		value := false
		return &value
	default:
		return nil
	}
}
