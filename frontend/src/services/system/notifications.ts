import {GetInbox, GetUnread, MarkAllRead, MarkRead, Remove, RemoveAllRead} from '../../../wailsjs/go/system/NotificationService'
import type {notification, system} from '../../../wailsjs/go/models'
import {adaptInboxEntry, type InboxEntry} from '../../utils/system/notification-inbox-compat'

export type {InboxEntry}
export type InboxDetail = notification.InboxDetail
export type InboxPage = Pick<notification.InboxPage, 'page' | 'pageSize' | 'total'> & {list: InboxEntry[]}
export type UnreadCount = system.NotificationUnread

// =============== 收件箱 Wails 桥接 ===============
// 说明：以账号作用域保护收件箱读写，投递 ID 在 WebView 中保持字符串。
export function fetchNotificationUnread(key: string): Promise<UnreadCount> {
  return GetUnread(key)
}

export async function fetchNotificationInbox(key: string, page: number): Promise<InboxPage> {
  const result = await GetInbox(key, page, 20)
  return {...result, list: result.list.map(adaptInboxEntry)}
}

export function markNotificationRead(key: string, id: string): Promise<system.NotificationReadResult> {
  return MarkRead(key, id)
}

export function markAllNotificationsRead(key: string): Promise<system.NotificationReadResult> {
  return MarkAllRead(key)
}

// 提交指定的已读投递，分批上限由 Go 侧处理。
export function removeNotifications(key: string, ids: string[]): Promise<system.NotificationRemoveResult> {
  return Remove(key, ids)
}

// 由服务端清理当前账号在全部分页中的已读投递。
export function removeAllReadNotifications(key: string): Promise<system.NotificationRemoveResult> {
  return RemoveAllRead(key)
}
