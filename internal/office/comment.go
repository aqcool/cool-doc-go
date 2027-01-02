package office

import "strings"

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

// commentRoots 只沿每条回复链走一次。缺少父批注或遇到环时，链上的批注各自成组。
func commentRoots(parents map[string]string) map[string]string {
	roots := make(map[string]string, len(parents))
	var path []string
	for start := range parents {
		path = path[:0]
		id := start
		for {
			if root, seen := roots[id]; seen {
				id = root
				break
			}
			parent, ok := parents[id]
			if !ok {
				id = ""
				break
			}
			path = append(path, id)
			roots[id] = "" // 遍历中再次遇到这个 ID 表示存在环。
			if parent == "" {
				break
			}
			id = parent
		}
		for _, child := range path {
			roots[child] = id
		}
	}
	for id, root := range roots {
		if root == "" {
			roots[id] = id
		}
	}
	return roots
}
