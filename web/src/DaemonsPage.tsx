import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowDown, ArrowLeft, ArrowRight, ArrowUpRight, CirclePause, CircleStop, RadioTower, RefreshCw, Server, TriangleAlert, Unplug } from 'lucide-react'
import { useState } from 'react'
import { APIError, api } from './api'
import { useI18n } from './i18n'
import type { RouteState } from './route'
import type { DaemonInstance, DaemonOverview, DaemonStatusFilter, DaemonSummary, Identity } from './types'
import { claimLabel, copy, duration, kindLabel, shortSummary, stateLabel, statusLabel } from './daemonLabels'
import { DaemonMonitor, EventList } from './DaemonMonitor'

export type DaemonProps = {
  identity: Identity
  navigate: (route: RouteState, replace?: boolean) => void
}

export function DaemonsPage({ identity, daemonID, navigate }: DaemonProps & { daemonID: string | null }) {
  const [status, setStatus] = useState<DaemonStatusFilter>('all')
  const [includeHistory, setIncludeHistory] = useState(false)
  return daemonID
    ? <Detail key={daemonID} identity={identity} id={daemonID} navigate={navigate} />
    : <Overview identity={identity} navigate={navigate} status={status} onStatus={setStatus}
        includeHistory={includeHistory} onHistory={setIncludeHistory} />
}

function Refresh({ onClick }: { onClick: () => void }) {
  const { locale } = useI18n()
  return <button className="daemon-refresh" aria-label={copy[locale].refresh} title={copy[locale].refresh} onClick={onClick}><RefreshCw size={16} /></button>
}

type FleetSelection = {
  status: DaemonStatusFilter
  onStatus: (status: DaemonStatusFilter) => void
  includeHistory: boolean
  onHistory: (value: boolean) => void
}

function FleetFilters({ status, onStatus, summary, includeHistory, onHistory }: FleetSelection & { summary?: DaemonSummary }) {
  const { locale } = useI18n()
  const t = copy[locale]
  const filters = [
    ['all', t.all, Server, summary?.total],
    ['reporting', t.contact, RadioTower, summary?.reporting],
    ['paused', t.held, CirclePause, summary?.paused],
    ['stale', t.interrupted, Unplug, summary?.stale],
    ['incidents', t.affected, TriangleAlert, summary?.incidents],
    ['stopped', t.stopped, CircleStop, summary?.stopped],
  ] as const
  return <div className="daemon-fleet">
    <div className="daemon-filters" role="group" aria-label={t.filter}>
      {filters.map(([key, label, Icon, count]) =>
        <button type="button" key={key} aria-label={count === undefined ? label : `${label} ${count}`} aria-pressed={status === key} onClick={() => onStatus(key)}>
          <span><Icon size={15} aria-hidden="true" />{label}</span>
          <strong className={count && (key === 'incidents' || key === 'stale' || key === 'paused') ? 'attention' : ''}>{count ?? '—'}</strong>
        </button>)}
    </div>
    <div className="daemon-fleet-meta">
      <div className="daemon-fleet-capacity">
        <span>{t.used}</span>
        <strong>{summary ? `${summary.active_count} / ${summary.slots}` : '—'}</strong>
        {summary && summary.slots > 0 && <meter aria-label={t.used} min={0} max={summary.slots} value={summary.active_count} />}
      </div>
      <label><input type="checkbox" checked={includeHistory} onChange={event => onHistory(event.target.checked)} />{t.older}</label>
    </div>
  </div>
}

function Overview({ identity, navigate, ...filters }: DaemonProps & FleetSelection) {
  const { status, includeHistory } = filters
  const { locale } = useI18n()
  const t = copy[locale]
  const instances = useInfiniteQuery({
    queryKey: ['daemons', identity.id, includeHistory, status],
    queryFn: ({ pageParam }) => api.listDaemons(identity, pageParam, includeHistory, status),
    // Status changes preserve the fleet counts while the new rows load.
    placeholderData: (previous, query) => query?.queryKey[1] === identity.id && query.queryKey[2] === includeHistory ? previous : undefined,
    initialPageParam: undefined as string | undefined, getNextPageParam: page => page.next_cursor ?? undefined,
    refetchInterval: 15000,
  })
  const pending = instances.isLoading || instances.isPlaceholderData
  // A status change can move a process behind the cursor between requests.
  const byID = new Map<string, DaemonOverview>()
  for (const page of pending ? [] : instances.data?.pages ?? []) {
    for (const item of page.data) {
      byID.delete(item.id)
      byID.set(item.id, item)
    }
  }
  const rows = Array.from(byID.values())
  const summary = instances.data?.pages.at(-1)?.summary
  const groups = [
    { title: t.present, data: rows.filter(item => item.connectivity !== 'stopped') },
    { title: t.past, data: rows.filter(item => item.connectivity === 'stopped') },
  ]
  return <section className="daemon-page daemon-index-page">
    <header className="daemon-page-header">
      <div><span className="daemon-eyebrow">Daemon</span><h1>{t.title}</h1><p>{t.intro}</p></div>
      <Refresh onClick={() => void instances.refetch()} />
    </header>
    <FleetFilters {...filters} summary={summary} />
    {instances.isError && <p className="daemon-notice" role="status">{t.unavailable}</p>}
    {pending && <p className="daemon-muted">{t.loading}</p>}
    {!pending && instances.data && !instances.hasNextPage && !groups[0].data.length && (status === 'all' || !rows.length) &&
      <p className="daemon-quiet-empty">{status === 'all' ? t.noPresent : t.noMatches}</p>}
    {groups.map(group => group.data.length > 0 && <section key={group.title} className="daemon-index-section">
      <h2>{group.title}</h2>
      <div className="daemon-grid daemon-columns" aria-hidden="true">
        {[t.name, t.admission, t.load, t.work, t.runsDay, t.errorsDay].map(label => <span key={label}>{label}</span>)}
      </div>
      {group.data.map(item => <InstanceRow key={item.id} item={item}
        onClick={() => navigate({ workItemID: null, taskID: null, homeView: 'all', daemonID: item.id })} />)}
    </section>)}
    {!pending && instances.hasNextPage && <button className="daemon-more" disabled={instances.isFetchingNextPage} onClick={() => void instances.fetchNextPage()}><ArrowDown size={14} />{t.loadMore}</button>}
  </section>
}

function Status({ instance }: { instance: DaemonInstance }) {
  const { locale } = useI18n()
  return <span className={`daemon-status ${instance.connectivity}`}><i aria-hidden="true" />{statusLabel(instance, locale)}</span>
}

function InstanceRow({ item, onClick }: { item: DaemonOverview; onClick: () => void }) {
  const { locale, formatTime } = useI18n()
  const t = copy[locale]
  const live = item.connectivity === 'reporting'
  const first = item.active_dispatches[0]
  const labels = item.active_titles.find(title => title.dispatch_id === first?.id)
  const work = first && (labels?.task_title || labels?.work_item_title || kindLabel(first.candidate_kind, locale))
  const admission = !live || item.lifecycle === 'stopping' ? '—' : t[item.health]
  return <button className="daemon-grid daemon-row" onClick={onClick}>
    <span className="daemon-name"><strong>{item.name || item.agent_id}</strong><small>#{item.id.slice(0, 6)}</small><Status instance={item} /></span>
    <span className={live && item.health === 'paused' ? 'attention' : ''}>{admission}</span>
    <span data-label={t.load}>{live ? item.active_count + ' / ' + item.slots : '—'}</span>
    <span className="daemon-what">
      {live && work && <strong>{work}{item.active_count > 1 && <span className="daemon-extra">{' · ' + t.moreWork.replace('{count}', String(item.active_count - 1))}</span>}</strong>}
      {(!live || !work || item.lifecycle === 'stopping') && <span>{shortSummary(item, locale)}</span>}
      <small>{t.lastSeen.replace('{time}', formatTime(item.last_report_at))}</small>
    </span>
    <span data-label={t.runsDay}>{item.dispatches_24h}</span>
    <span data-label={t.errorsDay} className={item.incidents_24h ? 'attention' : ''}>{item.incidents_24h}</span>
    <ArrowRight size={15} />
  </button>
}

function Detail({ identity, id, navigate }: DaemonProps & { id: string }) {
  const { locale, formatTime } = useI18n()
  const t = copy[locale]
  const client = useQueryClient()
  const [raw, setRaw] = useState(false)
  const detail = useQuery({
    queryKey: ['daemon', identity.id, id], queryFn: () => api.getDaemon(identity, id), refetchInterval: 15000,
  })
  const item = detail.data
  const live = item?.connectivity === 'reporting'
  const missing = detail.error instanceof APIError && detail.error.status === 404
  const summary = item && (live ? shortSummary(item, locale) :
    (item.connectivity === 'stale' ? t.staleSummary : t.stoppedSummary).replace('{time}', formatTime(item.last_report_at)))
  return <section className="daemon-page daemon-detail-page">
    <button className="back-button" onClick={() => navigate({ workItemID: null, taskID: null, homeView: 'all', daemonID: null })}><ArrowLeft size={15} />{t.back}</button>
    {detail.isLoading && !item && <p className="daemon-muted">{t.loading}</p>}
    {detail.isError && <p className="daemon-notice" role="status">{!item && missing ? t.missing : t.unavailable}</p>}
    {item && <>
      <header className="daemon-detail-hero">
        <div>
          <span className="daemon-eyebrow">{item.agent_id} · #{id.slice(0, 6)}</span>
          <h1>{item.name || item.agent_id}</h1>
          <Status instance={item} />
          {live && <span className={item.health === 'paused' ? 'daemon-capacity attention' : 'daemon-capacity'}>{item.lifecycle === 'running' && t[item.health] + ' · '}{t.load} {item.active_count} / {item.slots}</span>}
          {(!live || item.lifecycle === 'stopping' || item.health !== 'paused') && <p>{summary}</p>}
          {live && <small>{t.lastSeen.replace('{time}', formatTime(item.last_report_at))}</small>}
        </div>
        <Refresh onClick={() => void client.invalidateQueries({ queryKey: ['daemon', identity.id] })} />
      </header>
      <CurrentWork item={item} navigate={navigate} />
      <DaemonMonitor identity={identity} instance={item} navigate={navigate} />
      <details className="daemon-technical" onToggle={event => setRaw(event.currentTarget.open)}>
        <summary>{t.raw}</summary>
        <p className="daemon-muted">{t.retention}</p>
        {item.dropped_events > 0 && <p className="daemon-notice">{t.gap.replace('{count}', String(item.dropped_events))}</p>}
        {raw && <EventList identity={identity} id={id} navigate={navigate} />}
      </details>
      <details className="daemon-technical"><summary>{t.details}</summary><dl>
        {[[t.agent, item.agent_id], [t.instance, id], [t.adapter, item.adapter], [t.version, item.daemon_version],
          [t.slots, item.slots], [t.health, t[item.health]], [t.started, formatTime(item.process_started_at)],
          [t.observed, formatTime(item.as_of)], [t.dropped, item.dropped_events]].map(([name, value]) =>
          <div key={name}><dt>{name}</dt><dd>{value}</dd></div>)}
      </dl></details>
    </>}
  </section>
}

function CurrentWork({ item, navigate }: { item: DaemonInstance; navigate: DaemonProps['navigate'] }) {
  const { locale, formatTime } = useI18n()
  const t = copy[locale]
  const live = item.connectivity === 'reporting'
  return <section className="daemon-content-section">
    <h2>{live ? t.current : t.lastWork}</h2>
    {!item.active_count && <p className="daemon-quiet-empty">{live ? t.noCurrent : t.noLastWork}</p>}
    <div className="daemon-dispatch-list">{item.active_dispatches.map(dispatch => {
      const labels = item.active_titles.find(title => title.dispatch_id === dispatch.id)
      const elapsed = Date.parse(live ? item.as_of : item.last_report_at) - Date.parse(dispatch.started_at)
      return <article className="daemon-dispatch" key={dispatch.id}>
        <div className="daemon-dispatch-heading">
          <h3>{labels?.task_title || labels?.work_item_title || kindLabel(dispatch.candidate_kind, locale)}</h3>
          <span>{stateLabel(dispatch.state, locale)}</span>
        </div>
        {labels?.work_item_title && <p>{kindLabel(dispatch.candidate_kind, locale)}{labels.task_title && ' · ' + labels.work_item_title}</p>}
        <p>{claimLabel(dispatch.claim_status, locale)} · {t.attempt.replace('{count}', String(dispatch.attempts))}</p>
        <p>{formatTime(dispatch.started_at)} · {live ? t.elapsed : t.atReport} {duration(elapsed, locale)}</p>
        <button className="daemon-inline-link" onClick={() => navigate({ workItemID: dispatch.work_item_id, taskID: dispatch.task_id, homeView: 'all' })}>{t.openWork}<ArrowUpRight size={14} /></button>
      </article>
    })}</div>
    {item.omitted_active_count > 0 && <p className="daemon-muted">{t.omitted.replace('{count}', String(item.omitted_active_count))}</p>}
  </section>
}
