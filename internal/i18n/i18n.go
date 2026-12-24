package i18n

import (
	"fmt"
	"strings"
	"time"
)

// Lang is a language the app is written in.
type Lang string

const (
	ZH Lang = "zh"
	EN Lang = "en"
)

// Normalize maps a BCP 47 tag to a language this package has.
func Normalize(tag string) Lang {
	if strings.HasPrefix(strings.ToLower(tag), "en") {
		return EN
	}
	return ZH
}

// LocaleTag returns the tag for mygo's own texts and date controls.
func LocaleTag(l Lang) string {
	if l == EN {
		return "en"
	}
	return "zh-Hans"
}

// T returns the message for key in l, falling back to English and then key.
func T(l Lang, key string) string {
	if m, ok := messages[l]; ok {
		if s, ok := m[key]; ok {
			return s
		}
	}
	if s, ok := messages[EN][key]; ok {
		return s
	}
	return key
}

// F formats the message for key in l.
func F(l Lang, key string, args ...any) string {
	return fmt.Sprintf(T(l, key), args...)
}

// Date formats a time for the language, with the day and minute.
func Date(l Lang, t time.Time) string {
	if l == EN {
		return t.Format("Jan 2, 2006 15:04")
	}
	return t.Format("2006年1月2日 15:04")
}

var messages = map[Lang]map[string]string{
	ZH: {
		"app.projects":                    "项目",
		"app.new_project":                 "新建项目",
		"app.add":                         "添加",
		"app.all_todos":                   "所有任务",
		"app.open_count":                  "%d 项未完成",
		"app.add_task_hint":               "添加任务",
		"app.update_available":            "发现新版本 %s，点击更新",
		"app.quick_add_title":             "新建任务",
		"app.quick_add_hint":              "输入任务标题，回车添加任务…",
		"app.quick_add_hint_project":      "添加到「%s」…",
		"app.no_tasks":                    "还没有任务",
		"app.details":                     "详情",
		"app.select_task":                 "选择左侧任务查看详情",
		"app.select_hint":                 "点击任务标题即可编辑",
		"app.title":                       "标题",
		"app.due":                         "截止日期",
		"app.reminder":                    "提醒",
		"app.add_subtask":                 "添加子任务",
		"app.drop_as_subtask":             "作为子任务",
		"app.drop_to_root":                "松手移到顶层",
		"app.subtask_hint":                "子任务，按 Enter 保存",
		"app.delete_task":                 "删除任务",
		"app.confirm_delete":              "确定删除这个任务？",
		"app.cancel":                      "取消",
		"app.mark_done":                   "标记完成",
		"app.mark_undone":                 "标记为未完成",
		"app.add_reminder":                "设置提醒",
		"app.clear_reminder":              "清除提醒",
		"app.reminder_lead_0":             "准时",
		"app.reminder_lead_5":             "提前 5 分钟",
		"app.reminder_lead_10":            "提前 10 分钟",
		"app.reminder_lead_30":            "提前 30 分钟",
		"app.reminder_lead_60":            "提前 1 小时",
		"app.reminder_lead_1440":          "提前 1 天",
		"app.reminder_no_due_at":          "无日期 · %s 提醒",
		"app.reminder_at":                 "将在 %s 提醒",
		"app.delete_confirm_title":        "删除这个任务？",
		"app.delete_confirm_sub":          "评论和附件会一并删除，无法恢复。",
		"app.delete_forever":              "删除",
		"app.delete_short":                "删除",
		"app.comments":                    "评论",
		"app.expand":                      "展开或收起子任务",
		"app.comment_hint":                "写评论… 可直接粘贴图片，支持 Markdown",
		"app.preview_image":               "查看图片",
		"app.close_preview":               "关闭预览",
		"app.comment_send_hint":           "Enter 换行 · ⌘Enter 发送",
		"app.comment_edit_hint":           "Enter 换行 · ⌘Enter 保存 · Esc 取消",
		"app.edit_comment":                "编辑评论",
		"app.copy_comment":                "复制评论",
		"app.pin_comment":                 "置顶评论",
		"app.unpin_comment":               "取消置顶",
		"app.reorder_comment":             "拖动排序置顶评论",
		"app.done":                        "完成",
		"app.save":                        "保存",
		"app.search_palette_hint":         "搜索未完成的任务…",
		"app.search_palette_empty":        "没有匹配的任务",
		"app.search_move":                 "选择",
		"app.search_open":                 "打开",
		"app.search_close":                "关闭",
		"app.send":                        "发送",
		"app.image":                       "图片",
		"app.choose_image":                "选择图片…",
		"app.paste_image":                 "粘贴图片",
		"app.delete_comment":              "删除评论",
		"app.switch_language":             "English",
		"app.test_reminder":               "测试提醒（5 秒）",
		"app.notifications_denied":        "请在系统设置中允许通知",
		"app.dialog_add_image":            "添加图片",
		"app.dialog_images":               "图片",
		"app.pasted_image":                "粘贴的图片",
		"status.project_created":          "项目已创建",
		"status.todo_deleted":             "任务已删除",
		"status.comment_edited":           "评论已更新",
		"status.comment_copied":           "评论已复制",
		"status.copied":                   "已复制",
		"status.comment_deleted":          "评论已删除",
		"status.comment_restored":         "评论已恢复",
		"status.reminder_set":             "提醒已设置",
		"status.reminder_cleared":         "提醒已清除",
		"status.exported":                 "数据已导出",
		"status.sync_detached":            "数据已替换，同步已断开；请重新填写服务器和设备 token",
		"status.imported":                 "数据已导入",
		"status.restored":                 "备份已恢复",
		"status.backup_created":           "备份已创建",
		"status.test_sent":                "5 秒后发送测试提醒",
		"status.no_image":                 "剪贴板中没有图片",
		"app.reminder_error":              "提醒设置失败",
		"app.err_todo_not_found":          "找不到这个任务",
		"app.err_name_reserved":           "这个名称已被占用",
		"app.err_project_name_empty":      "项目名称不能为空",
		"app.err_tag_name_empty":          "标签名称不能为空",
		"app.err_unknown_project":         "找不到这个项目",
		"app.err_unknown_tag":             "找不到这个标签",
		"app.err_inbox_rename":            "收件箱不能重命名",
		"app.err_inbox_delete":            "收件箱不能删除",
		"app.err_no_inbox":                "找不到收件箱",
		"app.err_bad_color":               "颜色格式无效",
		"app.err_missing_todo":            "找不到任务",
		"app.err_no_project":              "请先选择项目",
		"app.err_title_empty":             "标题不能为空",
		"app.err_comment_empty":           "评论不能为空",
		"app.err_reminders_unavailable":   "提醒功能不可用",
		"app.err_attachments_unavailable": "附件功能不可用",
		"app.err_image_too_large":         "图片不能超过 20 MB",
		"app.err_image_invalid":           "图片无法读取",
		"app.err_unknown_image":           "找不到这张图片",
		"app.err_keychain_unavailable":    "系统钥匙串不可用",
		"app.err_workspace_key_missing":   "缺少工作区密钥，请重新配对",
		"app.err_missing_key_envelope":    "缺少密钥信封，请重新配对",
		"app.err_key_envelope_mismatch":   "密钥版本不匹配，请重新配对",
		"app.err_no_device_keys":          "没有可用的设备公钥，无法轮换密钥",
		"app.err_nothing_to_snapshot":     "还没有可同步的数据",
		"app.err_invalid_export":          "导入文件格式无效",
		"app.err_unsupported_export":      "不支持的导入文件版本",
		"app.err_backup_no_database":      "备份文件缺少数据库",
		"app.err_backup_no_pictures":      "备份文件缺少图片",
		"app.err_open_backup":             "无法打开备份文件",
		"app.err_read_backup":             "无法读取备份文件",
		"app.err_invalid_path":            "备份文件路径无效",
		"app.err_read_attachment":         "无法读取附件",
		"app.err_invalid_attachment":      "导入文件中的附件无效",
		"app.err_invalid_import":          "导入文件内容无效",
		"app.err_invalid_snapshot":        "同步快照无效",
		"app.err_sync_url":                "同步服务器地址无效",
		"app.err_plaintext_rejected":      "此工作区要求加密传输",
	},
	EN: {
		"app.projects":                    "Projects",
		"app.new_project":                 "New project",
		"app.add":                         "Add",
		"app.all_todos":                   "All tasks",
		"app.open_count":                  "%d open",
		"app.add_task_hint":               "Add a task",
		"app.update_available":            "Version %s is available. Click to update.",
		"app.quick_add_title":             "New task",
		"app.quick_add_hint":              "Type a task title and press Enter…",
		"app.quick_add_hint_project":      "Add to “%s”…",
		"app.no_tasks":                    "No tasks yet",
		"app.details":                     "Details",
		"app.select_task":                 "Select a task",
		"app.select_hint":                 "Click a task title to edit it",
		"app.title":                       "Title",
		"app.due":                         "Due date",
		"app.reminder":                    "Reminder",
		"app.add_subtask":                 "Add subtask",
		"app.drop_as_subtask":             "Make subtask",
		"app.drop_to_root":                "Release to move to the top level",
		"app.subtask_hint":                "Subtask, press Enter to save",
		"app.delete_task":                 "Delete task",
		"app.confirm_delete":              "Delete this task?",
		"app.cancel":                      "Cancel",
		"app.mark_done":                   "Mark complete",
		"app.mark_undone":                 "Mark incomplete",
		"app.add_reminder":                "Add reminder",
		"app.clear_reminder":              "Clear reminder",
		"app.reminder_lead_0":             "On time",
		"app.reminder_lead_5":             "5 minutes before",
		"app.reminder_lead_10":            "10 minutes before",
		"app.reminder_lead_30":            "30 minutes before",
		"app.reminder_lead_60":            "1 hour before",
		"app.reminder_lead_1440":          "1 day before",
		"app.reminder_no_due_at":          "No date · reminds %s",
		"app.reminder_at":                 "Reminds %s",
		"app.delete_confirm_title":        "Delete this task?",
		"app.delete_confirm_sub":          "Comments and attachments go with it. This can't be undone.",
		"app.delete_forever":              "Delete",
		"app.delete_short":                "Delete",
		"app.comments":                    "Comments",
		"app.expand":                      "Expand or collapse subtasks",
		"app.comment_hint":                "Write a comment… Paste an image directly, Markdown supported",
		"app.preview_image":               "Preview image",
		"app.close_preview":               "Close preview",
		"app.comment_send_hint":           "Enter for a new line · ⌘Enter to send",
		"app.comment_edit_hint":           "Enter for a new line · ⌘Enter to save · Esc to cancel",
		"app.edit_comment":                "Edit comment",
		"app.copy_comment":                "Copy comment",
		"app.pin_comment":                 "Pin comment",
		"app.unpin_comment":               "Unpin comment",
		"app.reorder_comment":             "Drag to reorder pinned comments",
		"app.done":                        "Done",
		"app.save":                        "Save",
		"app.search_palette_hint":         "Search unfinished tasks…",
		"app.search_palette_empty":        "No matching tasks",
		"app.search_move":                 "to move",
		"app.search_open":                 "to open",
		"app.search_close":                "to close",
		"app.send":                        "Send",
		"app.image":                       "Image",
		"app.choose_image":                "Choose image…",
		"app.paste_image":                 "Paste image",
		"app.delete_comment":              "Delete comment",
		"app.switch_language":             "中文",
		"app.test_reminder":               "Test reminder (5s)",
		"app.notifications_denied":        "Allow notifications in System Settings",
		"app.dialog_add_image":            "Add image",
		"app.dialog_images":               "Images",
		"app.pasted_image":                "Pasted image",
		"status.project_created":          "Project created",
		"status.todo_deleted":             "Task deleted",
		"status.comment_edited":           "Comment updated",
		"status.comment_copied":           "Comment copied",
		"status.copied":                   "Copied",
		"status.comment_deleted":          "Comment deleted",
		"status.comment_restored":         "Comment restored",
		"status.reminder_set":             "Reminder set",
		"status.reminder_cleared":         "Reminder cleared",
		"status.exported":                 "Data exported",
		"status.sync_detached":            "Data replaced; sync was disconnected. Enter the server and device token again.",
		"status.imported":                 "Data imported",
		"status.restored":                 "Backup restored",
		"status.backup_created":           "Backup created",
		"status.test_sent":                "Test notification in 5 seconds",
		"status.no_image":                 "No image on the clipboard",
		"app.reminder_error":              "Reminder failed",
		"app.err_todo_not_found":          "Task not found",
		"app.err_name_reserved":           "That name is reserved",
		"app.err_project_name_empty":      "Project name cannot be empty",
		"app.err_tag_name_empty":          "Tag name cannot be empty",
		"app.err_unknown_project":         "Project not found",
		"app.err_unknown_tag":             "Tag not found",
		"app.err_inbox_rename":            "The Inbox cannot be renamed",
		"app.err_inbox_delete":            "The Inbox cannot be deleted",
		"app.err_no_inbox":                "No Inbox to move tasks to",
		"app.err_bad_color":               "Invalid color value",
		"app.err_missing_todo":            "Task not found",
		"app.err_no_project":              "No project selected",
		"app.err_title_empty":             "Title cannot be empty",
		"app.err_comment_empty":           "Comment cannot be empty",
		"app.err_reminders_unavailable":   "Reminders are unavailable",
		"app.err_attachments_unavailable": "Attachments are unavailable",
		"app.err_image_too_large":         "Image is larger than 20 MB",
		"app.err_image_invalid":           "Image cannot be read",
		"app.err_unknown_image":           "Image not found",
		"app.err_keychain_unavailable":    "Keychain is unavailable",
		"app.err_workspace_key_missing":   "Workspace key is missing; pair this device again",
		"app.err_missing_key_envelope":    "Missing key envelope; pair this device again",
		"app.err_key_envelope_mismatch":   "Key version does not match; pair this device again",
		"app.err_no_device_keys":          "No device public keys available for key rotation",
		"app.err_nothing_to_snapshot":     "Nothing to snapshot yet",
		"app.err_invalid_export":          "Invalid import file",
		"app.err_unsupported_export":      "Unsupported import file version",
		"app.err_backup_no_database":      "Backup has no database",
		"app.err_backup_no_pictures":      "Backup has no pictures",
		"app.err_open_backup":             "Could not open the backup",
		"app.err_read_backup":             "Could not read the backup",
		"app.err_invalid_path":            "Invalid path in the backup",
		"app.err_read_attachment":         "Could not read the attachment",
		"app.err_invalid_attachment":      "Invalid attachment in the import",
		"app.err_invalid_import":          "Invalid import data",
		"app.err_invalid_snapshot":        "Invalid sync snapshot",
		"app.err_sync_url":                "Invalid sync server URL",
		"app.err_plaintext_rejected":      "This workspace requires encryption",
	},
}
