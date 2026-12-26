import type { DaemonDispatch, DaemonEvent, DaemonInstance } from './types'

export const copy = {
  en: {
    title: 'Local agents', intro: 'Instances with recent incidents or paused admission appear first. Updates every 15 seconds.',
    all: 'All instances', affected: 'Incidents · 24h', filter: 'Filter Daemons by status', noMatches: 'No Daemons match this filter.',
    contact: 'Reporting', interrupted: 'No contact', held: 'Paused', used: 'Slots in use',
    name: 'Instance', work: 'Work', admission: 'Admission', load: 'Slots', runsDay: 'Runs · 24h', errorsDay: 'Incidents · 24h',
    elapsed: 'Elapsed', atReport: 'Elapsed at report', currentInstance: 'This instance', sameAgent: 'All instances', scope: 'History and health scope',
    aggregate: 'Includes all retained instances of Agent {agent}, including concurrent processes.',
    analysis: 'Execution health', day: '24 hours', week: '7 days', period: 'Time range', ends: 'Dispatches', errors: 'Incidents', nonIncident: 'No incident reported',
    streak: 'Consecutive incidents', latest: 'Last confirmed result', none: 'None in range', acknowledged: 'Confirmed results',
    retries: 'Retried dispatches', pauses: 'Admission pauses', quarantines: 'Quarantines',
    trend: 'Dispatches and incidents by Core receive time', warning: 'An instance reported dropped events. History and counts may be incomplete.',
    definition: 'Counts use Core receive time. A confirmed business failure or request for human help counts as a delivered result.',
    history: 'Execution history', historyNote: 'Dispatch endings received by Core in the last 30 days, newest first. Start times use the end time and duration reported by the Daemon.',
    emptyRuns: 'No dispatch endings recorded.', startedAt: 'Start', timeSpent: 'Duration', tries: 'Attempts', result: 'Result',
    missingWork: 'Work unavailable', raw: 'Instance events', openInstance: 'Open instance', noDetails: 'No linked events.',
    incident: 'Execution incident', declined: 'Not taken', unconfirmed: 'Unconfirmed', applied: 'Result confirmed', requested: 'Stopped by request',
    moreWork: '+{count} more',
    present: 'Running or awaiting contact', past: 'Stopped', noPresent: 'No Daemons have reported recently.',
    older: 'Include older instances (30+ days)', choose: 'Open an instance', back: 'All Daemons',
    refresh: 'Refresh', loading: 'Reading Daemons…', unavailable: 'Kairos could not refresh these observations. The last received report may still be shown.',
    missing: 'This Daemon could not be found.', reporting: 'Recently reported', stale: 'No recent report', stopped: 'Stopped', daemonStopping: 'Stopping',
    reportingActive: '{count} dispatches in progress', reportingOne: 'One dispatch in progress', reportingIdle: 'No dispatch in progress',
    reportingPaused: 'Paused before taking new work', stoppingSummary: 'Shutting down; no new work will be accepted.',
    staleSummary: 'Kairos has not heard from this Daemon recently. Its last report arrived {time}; current work is unknown.',
    stoppedSummary: 'This Daemon reported that it stopped. Its last report arrived {time}.',
    lastSeen: 'Last report {time}', lastSnapshot: 'The last report showed {count} dispatches in progress.', lastSnapshotOne: 'One dispatch was in progress in the last report.',
    staleWorkUnknown: 'Current work cannot be confirmed.', stoppedNoWork: 'No unfinished dispatch was recorded at exit.',
    current: 'Current work', lastWork: 'Work in the last report', noCurrent: 'No dispatch is in progress.',
    noLastWork: 'No dispatch was recorded in the last report.', omitted: '{count} more dispatches were omitted from the report.',
    noActivity: 'No activity is available from the last 30 days.', loadingActivity: 'Reading recent activity…',
    retention: 'Activity records are retained for 30 days.',
    gap: '{count} events were dropped locally; this history may have gaps.', details: 'Technical details',
    agent: 'Agent identity', instance: 'Instance ID', adapter: 'Adapter', version: 'Version', slots: 'Concurrent slots',
    started: 'Process started', observed: 'Observed at', health: 'Health at last report',
    healthy: 'Ready to accept work', paused: 'Paused admission', unknown: 'Not yet known', dropped: 'Dropped events',
    taskWork: 'Task work', planning: 'Blackboard planning', completion: 'Blackboard completion', acceptance: 'Work acceptance',
    prepared: 'Preparing', claimed: 'Claimed', starting: 'Starting', running: 'Running', finalizing: 'Finishing',
    stopping: 'Stopping', finishedState: 'Finished', lostState: 'Lost',
    notAttempted: 'Claim not attempted', uncertain: 'Claim response uncertain', active: 'Claim active', ended: 'Claim ended',
    attempt: 'Attempt {count}', openWork: 'Open related work', loadMore: 'Load more', outcomeApplied: 'Outcome saved', outcomeUnconfirmed: 'Outcome not confirmed', duration: '{value} ms',
  },
  'zh-CN': {
    title: 'Daemon 总览', intro: '优先显示暂停接单或近 24 小时有运行异常的实例。每 15 秒刷新一次。',
    all: '全部实例', affected: '24h 有异常', filter: '按状态筛选 Daemon', noMatches: '没有符合当前筛选条件的实例。',
    contact: '最近有上报', interrupted: '上报中断', held: '暂停接单', used: '已占用并发槽位',
    name: '实例', work: '工作', admission: '接单状态', load: '并发', runsDay: '24h 调度', errorsDay: '24h 异常',
    elapsed: '已运行', atReport: '上报时已运行', currentInstance: '当前实例', sameAgent: '全部实例', scope: '历史与健康统计范围',
    aggregate: '包含 Agent {agent} 保留的所有实例，包括同时运行的进程。',
    analysis: '运行健康', day: '近 24 小时', week: '近 7 天', period: '统计时段', ends: '调度次数', errors: '运行异常', nonIncident: '未报告异常',
    streak: '连续异常', latest: '最近确认写入', none: '时段内暂无', acknowledged: '结果已确认',
    retries: '发生重试的调度', pauses: '暂停接单次数', quarantines: '候选隔离次数',
    trend: '按 Core 接收时间统计的调度和异常', warning: '有实例报告过事件丢失，执行历史和统计可能不完整。',
    definition: '按 Core 收到上报的时间统计。业务失败或请求人工介入的结果已确认写入时，计入已确认结果。',
    history: '执行历史', historyNote: '按接收时间倒序显示 Core 最近 30 天收到的调度结束记录。开始时间由 Daemon 上报的结束时间和耗时估算。',
    emptyRuns: '暂无已结束的调度记录。', startedAt: '开始时间', timeSpent: '耗时', tries: '尝试次数', result: '结果',
    missingWork: '未关联工作', raw: '实例事件', openInstance: '查看实例', noDetails: '暂无关联事件。',
    incident: '运行异常', declined: '未接手', unconfirmed: '结果未确认', applied: '已确认写入', requested: '按要求停止',
    moreWork: '另有 {count} 项',
    present: '运行中或待确认', past: '已停止', noPresent: '最近还没有 Daemon 上报。',
    older: '包含超过 30 天未上报的实例', choose: '查看运行情况', back: '返回全部 Daemon',
    refresh: '刷新', loading: '正在读取 Daemon…', unavailable: '暂时无法更新观测信息。页面可能仍显示上次收到的数据。',
    missing: '找不到这个 Daemon。', reporting: '最近有上报', stale: '上报中断', stopped: '已停止', daemonStopping: '正在退出',
    reportingActive: '{count} 项调度进行中', reportingOne: '1 项调度进行中', reportingIdle: '当前没有调度',
    reportingPaused: '已暂停领取新工作', stoppingSummary: '正在退出，不再领取新的工作。',
    staleSummary: 'Kairos 最近没有收到这个 Daemon 的报告。最后一次上报于 {time}；当前执行情况无法确认。',
    stoppedSummary: '这个 Daemon 已报告退出。最后一次上报于 {time}。',
    lastSeen: '最后上报 {time}', lastSnapshot: '上次报告显示 {count} 项调度进行中。', lastSnapshotOne: '上次报告显示 1 项调度进行中。',
    staleWorkUnknown: '当前工作无法确认。', stoppedNoWork: '退出时未记录未结束的调度。',
    current: '正在做的工作', lastWork: '上次报告的工作', noCurrent: '当前没有正在处理的调度。',
    noLastWork: '上次报告没有记录进行中的调度。', omitted: '另有 {count} 项调度未列出详情。',
    noActivity: '最近 30 天没有可用的活动记录。', loadingActivity: '正在读取最近活动…',
    retention: '活动记录保留 30 天。',
    gap: '本地丢弃了 {count} 条事件，这段历史可能不完整。', details: '技术信息',
    agent: 'Agent 身份', instance: '实例 ID', adapter: '适配器', version: '版本', slots: '并发槽位',
    started: '进程启动', observed: '服务端观测时间', health: '上次报告的健康状态',
    healthy: '可以接单', paused: '暂停接单', unknown: '尚未确认', dropped: '丢弃的事件',
    taskWork: '执行 Task', planning: '规划 Blackboard', completion: '完成 Blackboard', acceptance: '验收工作',
    prepared: '准备中', claimed: '已领取', starting: '启动中', running: '执行中', finalizing: '收尾中',
    stopping: '停止中', finishedState: '已结束', lostState: '已丢失',
    notAttempted: '尚未领取 Claim', uncertain: 'Claim 结果待确认', active: 'Claim 有效', ended: 'Claim 已结束',
    attempt: '第 {count} 次尝试', openWork: '打开相关工作', loadMore: '加载更多', outcomeApplied: '结果已写入', outcomeUnconfirmed: '结果尚未确认写入', duration: '{value} 毫秒',
  },
} as const

export const eventNames: Record<string, [string, string]> = {
  admission_paused: ['Paused taking work', '暂停接单'], admission_resumed: ['Resumed taking work', '恢复接单'],
  claim_acquired: ['Claimed work', '领取了工作'], harness_started: ['Started execution', '开始执行'],
  harness_retry: ['Retried execution', '重新尝试执行'], outcome_applied: ['Saved the outcome', '写入了结果'],
  dispatch_ended: ['Finished a dispatch', '结束了一次调度'], candidate_quarantined: ['Paused this candidate', '暂缓这个候选工作'],
  shutdown_started: ['Began shutting down', '开始退出'], daemon_stopped: ['Stopped', '已退出'],
}

export const outcomeNames: Record<string, [string, string]> = {
  completed: ['Completed', '已完成'], decomposed: ['Split into tasks', '已拆分任务'],
  retryable_failure: ['Will retry', '需要重试'], work_item_failure: ['Work failed', '工作失败'],
  human_intervention_required: ['Needs a person', '需要人工处理'], candidate_declined: ['Declined this work', '未接手这项工作'],
  create_task: ['Created a task', '创建了 Task'], submit_completion: ['Submitted completion', '提交了完成结果'],
  accept_completion: ['Accepted completion', '验收了完成结果'],
}

export const reasonNames: Record<string, [string, string]> = {
  lost: ['Execution lost', '执行丢失'], requested: ['Stop requested', '收到停止请求'], lease_lost: ['Claim lease lost', 'Claim 租约失效'],
  authority_lost: ['Claim authority lost', '失去 Claim 权限'], runtime_failure: ['Execution failed', '执行失败'],
  protocol_error: ['Invalid execution result', '执行结果无效'], core_rejected: ['Core rejected the request', 'Core 拒绝请求'],
}

export type Language = 'en' | 'zh-CN'

export function statusLabel(instance: DaemonInstance, locale: Language) {
  return instance.connectivity === 'reporting' && instance.lifecycle === 'stopping' ? copy[locale].daemonStopping : copy[locale][instance.connectivity]
}
export function kindLabel(kind: DaemonDispatch['candidate_kind'], locale: Language) {
  const t = copy[locale]
  return { task: t.taskWork, empty_blackboard: t.planning, blackboard_completion: t.completion, work_item_acceptance: t.acceptance }[kind]
}
export function stateLabel(state: DaemonDispatch['state'], locale: Language) {
  const t = copy[locale]
  return { prepared: t.prepared, claimed: t.claimed, starting: t.starting, running: t.running,
    finalizing: t.finalizing, stopping: t.stopping, finished: t.finishedState, lost: t.lostState }[state]
}
export function claimLabel(status: DaemonDispatch['claim_status'], locale: Language) {
  const t = copy[locale]
  return { not_attempted: t.notAttempted, uncertain: t.uncertain, active: t.active, ended: t.ended }[status]
}
export function shortSummary(instance: DaemonInstance, locale: Language) {
  const t = copy[locale]
  if (instance.connectivity !== 'reporting') return instance.active_count === 1 ? t.lastSnapshotOne : instance.active_count > 1 ? t.lastSnapshot.replace('{count}', String(instance.active_count)) : instance.connectivity === 'stale' ? t.staleWorkUnknown : t.stoppedNoWork
  if (instance.lifecycle === 'stopping') return t.stoppingSummary
  if (instance.health === 'paused') return t.reportingPaused
  return instance.active_count === 1 ? t.reportingOne : (instance.active_count > 1 ? t.reportingActive : t.reportingIdle).replace('{count}', String(instance.active_count))
}

export function eventSummary(event: DaemonEvent, locale: Language) {
  const t = copy[locale]
  const side = locale === 'en' ? 0 : 1
  const state = event.details.state && ['prepared', 'claimed', 'starting', 'running', 'finalizing', 'stopping', 'finished', 'lost'].includes(event.details.state)
    ? stateLabel(event.details.state as DaemonDispatch['state'], locale) : event.details.state
  return [event.candidate_kind ? kindLabel(event.candidate_kind, locale) : null, state,
    event.details.attempts !== undefined ? t.attempt.replace('{count}', String(event.details.attempts)) : null,
    event.details.outcome ? outcomeNames[event.details.outcome]?.[side] ?? event.details.outcome : null,
    event.details.applied === true ? t.outcomeApplied : event.details.applied === false && event.details.outcome ? t.outcomeUnconfirmed : null,
    event.details.duration_ms !== undefined ? t.duration.replace('{value}', String(event.details.duration_ms)) : null,
    event.details.reason ? reasonNames[event.details.reason]?.[side] ?? event.details.reason : null].filter(Boolean).join(' · ')
}

export function duration(ms: number, locale: Language) {
  if (!Number.isFinite(ms) || ms < 0) return '—'
  if (ms < 1000) return copy[locale].duration.replace('{value}', String(ms))
  const seconds = Math.floor(ms / 1000)
  const hours = Math.floor(seconds / 3600)
  const minutes = Math.floor(seconds / 60) % 60
  const [h, m, s] = locale === 'en' ? ['h', 'm', 's'] : ['小时', '分', '秒']
  if (hours) return hours + h + ' ' + minutes + m
  return (minutes ? minutes + m + ' ' : '') + (seconds % 60) + s
}
