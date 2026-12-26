import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { ArrowDown, ArrowUpRight, ChevronDown } from 'lucide-react'
import { useState } from 'react'
import { api } from './api'
import { useI18n } from './i18n'
import type { DaemonHealthReport, DaemonInstance, DaemonRun, DaemonScope, DaemonWindow } from './types'
import type { DaemonProps } from './DaemonsPage'
import { copy, duration, eventNames, eventSummary, kindLabel, outcomeNames, reasonNames } from './daemonLabels'

type MonitorProps = DaemonProps & { instance: DaemonInstance }

export function DaemonMonitor({ identity, instance, navigate }: MonitorProps) {
  const { locale } = useI18n()
  const t = copy[locale]
  const [scope, setScope] = useState<DaemonScope>('instance')
  const [window, setWindow] = useState<DaemonWindow>('24h')
  const id = instance.id
  const health = useQuery({
    queryKey: ['daemon', identity.id, id, 'health', scope, window],
    queryFn: () => api.getDaemonHealth(identity, id, scope, window), refetchInterval: 15000,
  })
  const runs = useInfiniteQuery({
    queryKey: ['daemon', identity.id, id, 'runs', scope],
    queryFn: ({ pageParam }) => api.listDaemonRuns(identity, id, scope, pageParam),
    initialPageParam: undefined as string | undefined, getNextPageParam: page => page.next_cursor ?? undefined,
    refetchInterval: 15000,
  })
  const history = runs.data?.pages.flatMap(page => page.data) ?? []
  return <>
    <section className="daemon-content-section daemon-health">
      <div className="daemon-switch" role="group" aria-label={t.scope}>
        <button aria-pressed={scope === 'instance'} onClick={() => setScope('instance')}>{t.currentInstance}</button>
        <button aria-pressed={scope === 'agent'} onClick={() => setScope('agent')}>{t.sameAgent} · {instance.agent_id}</button>
      </div>
      {scope === 'agent' && <p className="daemon-muted">{t.aggregate.replace('{agent}', instance.agent_id)}</p>}
      {(health.data?.has_gaps || instance.dropped_events > 0) && <p className="daemon-notice">{t.warning}</p>}
      <div className="daemon-health-heading">
        <h2>{t.analysis}</h2>
        <div className="daemon-switch" role="group" aria-label={t.period}>
          <button aria-pressed={window === '24h'} onClick={() => setWindow('24h')}>{t.day}</button>
          <button aria-pressed={window === '7d'} onClick={() => setWindow('7d')}>{t.week}</button>
        </div>
      </div>
      {health.isError && <p className="daemon-notice" role="status">{t.unavailable}</p>}
      {health.isLoading && <p className="daemon-muted">{t.loadingActivity}</p>}
      {health.data && <Health key={scope + window} data={health.data} />}
    </section>
    <section className="daemon-content-section">
      <h2>{t.history}</h2>
      <p className="daemon-muted">{t.historyNote}</p>
      {runs.isError && <p className="daemon-notice" role="status">{t.unavailable}</p>}
      {runs.isLoading && <p className="daemon-muted">{t.loadingActivity}</p>}
      {runs.data && history.length === 0 && <p className="daemon-quiet-empty">{t.emptyRuns}</p>}
      {history.length > 0 && <div className="daemon-run-grid daemon-columns" aria-hidden="true">
        {[t.work, t.startedAt, t.timeSpent, t.tries, t.result].map(label => <span key={label}>{label}</span>)}
      </div>}
      {history.map(run => <Run key={run.instance_id + ':' + run.end.sequence} run={run} identity={identity} aggregate={scope === 'agent'} navigate={navigate} />)}
      {runs.hasNextPage && <button className="daemon-more" disabled={runs.isFetchingNextPage} onClick={() => void runs.fetchNextPage()}><ArrowDown size={14} />{t.loadMore}</button>}
    </section>
  </>
}

function Health({ data }: { data: DaemonHealthReport }) {
  const { locale, formatTime } = useI18n()
  const t = copy[locale]
  const [selection, select] = useState<number | null>(null)
  const peak = Math.max(1, ...data.buckets.map(bucket => bucket.dispatches))
  const caption = (index: number) => {
    const bucket = data.buckets[index]
    return [formatTime(bucket.start) + ' – ' + formatTime(data.buckets[index + 1]?.start ?? data.as_of),
      t.ends + ' ' + bucket.dispatches, t.errors + ' ' + bucket.incidents].join(' · ')
  }
  return <>
    <dl className="daemon-stats">
      <div><dt>{t.ends}</dt><dd>{data.dispatches}</dd></div>
      <div><dt>{t.acknowledged}</dt><dd>{data.applied}</dd></div>
      <div><dt>{t.errors}</dt><dd className={data.incidents ? 'attention' : ''}>{data.incidents}</dd></div>
      <div><dt>{t.streak}</dt><dd className={data.consecutive_incidents ? 'attention' : ''}>{data.consecutive_incidents}</dd></div>
    </dl>
    <figure className="daemon-trend">
      <div className="daemon-trend-labels"><span>{t.nonIncident}</span><span>{t.errors}</span><small>{t.latest} · {data.last_applied_at ? formatTime(data.last_applied_at) : t.none}</small></div>
      <div className="daemon-bars" role="group" aria-label={t.trend}>
        {data.buckets.map((bucket, index) => <button key={index} aria-label={caption(index)} title={caption(index)}
          aria-pressed={selection === index} onClick={() => select(selection === index ? null : index)}>
          <i style={{ height: 100 * (bucket.dispatches - bucket.incidents) / peak + '%' }} />
          <i style={{ height: 100 * bucket.incidents / peak + '%' }} />
        </button>)}
      </div>
      <figcaption aria-live="polite">{selection === null
        ? <><span>{formatTime(data.buckets[0].start)}</span><span>{formatTime(data.as_of)}</span></>
        : <span>{caption(selection)}</span>}</figcaption>
    </figure>
    {data.incidents > 0 && <div className="daemon-reasons">
      {data.reasons.map(({ reason, count }) =>
        <span key={reason}>{reasonNames[reason]?.[locale === 'en' ? 0 : 1] ?? reason} <b>{count}</b></span>)}
    </div>}
    <div className="daemon-signals">{[[t.retries, data.retried], [t.pauses, data.pauses], [t.quarantines, data.quarantined]].map(([name, count]) =>
      <span key={name}>{name} <b className={count ? 'attention' : ''}>{count}</b></span>)}</div>
    <p className="daemon-muted">{t.definition}</p>
  </>
}

function Run({ identity, run, aggregate, navigate }: DaemonProps & { run: DaemonRun; aggregate: boolean }) {
  const { locale, formatTime } = useI18n()
  const t = copy[locale]
  const [open, setOpen] = useState(false)
  const event = run.end
  const { attempts, duration_ms: ms, outcome, reason } = event.details
  const start = ms === undefined ? NaN : Date.parse(event.occurred_at) - ms
  const title = run.task_title || run.work_item_title || (event.candidate_kind && kindLabel(event.candidate_kind, locale)) || event.work_item_id || t.missingWork
  const lang = locale === 'en' ? 0 : 1
  const result = run.result === 'applied' && outcome ? outcomeNames[outcome]?.[lang] ?? outcome
    : run.result === 'stopped' ? t.requested : t[run.result]
  return <article className="daemon-run">
    <button className="daemon-run-grid" aria-expanded={open} onClick={() => setOpen(!open)}>
      <span><strong>{title}</strong>{run.task_title && <small>{run.work_item_title}</small>}{aggregate && <small>#{run.instance_id.slice(0, 6)}</small>}</span>
      <span data-label={t.startedAt}>{Number.isFinite(new Date(start).getTime()) ? formatTime(new Date(start).toISOString()) : '—'}</span>
      <span data-label={t.timeSpent}>{ms !== undefined ? duration(ms, locale) : '—'}</span>
      <span data-label={t.tries}>{attempts ?? '—'}</span>
      <span className={'daemon-result ' + run.result}>{result}
        {reason && reason !== 'requested' && <small>{reasonNames[reason]?.[lang] ?? reason}</small>}
      </span>
      <ChevronDown size={15} />
    </button>
    {open && <div className="daemon-run-details">
      <div className="daemon-run-links">
        {event.work_item_id && <button className="daemon-inline-link" onClick={() => navigate({ workItemID: event.work_item_id, taskID: event.task_id, homeView: 'all' })}>{t.openWork}<ArrowUpRight size={14} /></button>}
        {aggregate && <button className="daemon-inline-link" onClick={() => navigate({ daemonID: run.instance_id, workItemID: null, taskID: null, homeView: 'all' })}>{t.openInstance} #{run.instance_id.slice(0, 6)}<ArrowUpRight size={14} /></button>}
      </div>
      {event.dispatch_id
        ? <EventList identity={identity} id={run.instance_id} navigate={navigate} dispatch={event.dispatch_id} />
        : <p className="daemon-muted">{formatTime(event.occurred_at)} · {eventSummary(event, locale) || t.noDetails}</p>}
    </div>}
  </article>
}

export function EventList({ identity, id, navigate, dispatch }: DaemonProps & { id: string; dispatch?: string }) {
  const { locale, formatTime } = useI18n()
  const t = copy[locale]
  const events = useInfiniteQuery({
    queryKey: ['daemon', identity.id, id, 'events', dispatch],
    queryFn: ({ pageParam }) => api.listDaemonEvents(identity, id, pageParam, dispatch),
    initialPageParam: undefined as string | undefined, getNextPageParam: page => page.next_cursor ?? undefined,
    refetchInterval: 15000,
  })
  const rows = events.data?.pages.flatMap(page => page.data) ?? []
  return <>
    {events.isError && <p className="daemon-notice" role="status">{t.unavailable}</p>}
    {events.isLoading && <p className="daemon-muted">{t.loadingActivity}</p>}
    {events.data && !rows.length && <p className="daemon-quiet-empty">{dispatch ? t.noDetails : t.noActivity}</p>}
    <div className="daemon-timeline">{rows.map(event => <article className="daemon-timeline-entry" key={event.sequence}>
      <i aria-hidden="true" /><div>
        <div className="daemon-event-heading">
          <h3>{eventNames[event.kind]?.[locale === 'en' ? 0 : 1] ?? event.kind.replaceAll('_', ' ')}</h3>
          <time>{formatTime(event.occurred_at)}</time>
        </div>
        {eventSummary(event, locale) && <p>{eventSummary(event, locale)}</p>}
        {!dispatch && event.work_item_id && <button className="daemon-inline-link" onClick={() => navigate({ workItemID: event.work_item_id, taskID: event.task_id, homeView: 'all' })}>{t.openWork}<ArrowUpRight size={13} /></button>}
      </div>
    </article>)}</div>
    {events.hasNextPage && <button className="daemon-more" disabled={events.isFetchingNextPage} onClick={() => void events.fetchNextPage()}><ArrowDown size={14} />{t.loadMore}</button>}
  </>
}
