// sourceHistory.ts — 设置页「历史配置」下拉的开合状态机（纯逻辑）。
//
// 三个下拉（点播源 / 直播源 / 证书豁免）同一时刻最多展开一个：
//   - 点当前已展开的按钮 → 收起（''）
//   - 点其它按钮 → 收起旧的、展开新的
// 之前各自维护布尔值且先关后翻转，导致点「收起历史」反而重新打开。
export type SourceHistoryKind = 'vod' | 'live' | 'tls'

/** 当前展开的面板；'' 表示全部收起。 */
export type SourceHistoryState = SourceHistoryKind | ''

export const SOURCE_HISTORY_CLOSED: SourceHistoryState = ''

/** 计算点击某个历史按钮后的状态。 */
export function nextSourceHistory(current: SourceHistoryState, kind: SourceHistoryKind): SourceHistoryState {
  // 关键：先取当前值再比较，不能先关闭再取反（会永远变成打开）。
  return current === kind ? SOURCE_HISTORY_CLOSED : kind
}
