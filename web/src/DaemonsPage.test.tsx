// @vitest-environment jsdom

import '@testing-library/jest-dom/vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { APIError, api } from './api'
import { DaemonsPage } from './DaemonsPage'
import { I18nProvider } from './i18n'
import type { DaemonOverview, Identity, DaemonHealthReport } from './types'

const identity: Identity = { id: 'operator', kind: 'human', role: '' }
const instance: DaemonOverview = {
  dispatches_24h: 5, incidents_24h: 2, active_titles: [{ dispatch_id: 'dispatch-a', task_title: 'Draft', work_item_title: 'Build guide' }],
  id: '4d383a89-154a-4794-bac3-e61cb8b3a6e4', name: 'Office', agent_id: 'agent-a',
  process_started_at: '2026-09-20T12:00:00Z', registered_at: '2026-09-20T12:00:00Z',
  last_report_at: '2026-09-20T12:01:00Z', stopped_at: null, daemon_version: 'dev', adapter: 'codex',
  slots: 2, tags: [], lifecycle: 'running', health: 'paused', connectivity: 'stale', as_of: '2026-09-20T12:02:00Z',
  active_count: 1, active_dispatches: [{ id: 'dispatch-a', candidate_kind: 'task', work_item_id: 'work-a',
    task_id: 'task-a', claim_id: 'claim-a', claim_status: 'uncertain', state: 'running', attempts: 1, started_at: '2026-09-20T12:00:30Z' }],
  omitted_active_count: 0, dropped_events: 0, last_revision: 2,
}

const summary = { total: 1, reporting: 0, stale: 1, paused: 0, stopped: 0, incidents: 1, active_count: 0, slots: 0 }
const health: DaemonHealthReport = {
  as_of: instance.as_of, buckets: [{ start: instance.last_report_at, dispatches: 5, incidents: 2 }], dispatches: 5, incidents: 2, applied: 3,
  consecutive_incidents: 2, retried: 1, pauses: 0, quarantined: 1, last_applied_at: instance.last_report_at, has_gaps: false, reasons: [{ reason: 'protocol_error', count: 2 }],
}

beforeEach(() => {
  vi.spyOn(api, 'getDaemonHealth').mockResolvedValue(health)
  vi.spyOn(api, 'listDaemonRuns').mockResolvedValue({ data: [], next_cursor: null })
  localStorage.setItem('kairos-console-locale', 'en')
  vi.spyOn(api, 'listDaemons').mockResolvedValue({ data: [instance], next_cursor: null, summary, as_of: instance.as_of })
  vi.spyOn(api, 'getDaemon').mockResolvedValue(instance)
  vi.spyOn(api, 'listDaemonEvents').mockResolvedValue({ data: [{ sequence: 1, kind: 'dispatch_ended', candidate_kind: 'task', occurred_at: '2026-09-20T12:00:30Z', received_at: '2026-09-20T12:00:31Z', dispatch_id: 'dispatch-a', work_item_id: 'work-a', task_id: 'task-a', claim_id: 'claim-a', details: { state: 'finished', outcome: 'candidate_declined', applied: false, attempts: 2, duration_ms: 2000 } }], next_cursor: null })
})
afterEach(() => { cleanup(); vi.restoreAllMocks(); localStorage.clear() })

function renderPage(daemonID: string | null, navigate = vi.fn()) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(<QueryClientProvider client={client}><I18nProvider><DaemonsPage identity={identity} daemonID={daemonID} navigate={navigate} /></I18nProvider></QueryClientProvider>)
  return navigate
}

it('shows an instance card before opening its work and history', async () => {
  const navigate = renderPage(null)
  expect(await screen.findByRole('heading', { name: 'Local agents' })).toBeInTheDocument()
  expect(await screen.findByText('One dispatch was in progress in the last report.')).toBeInTheDocument()
  expect(screen.queryByRole('heading', { name: 'Work in the last report' })).not.toBeInTheDocument()
  expect(api.getDaemon).not.toHaveBeenCalled()
  await userEvent.setup().click(screen.getByRole('button', { name: /Office/ }))
  expect(navigate).toHaveBeenCalledWith(expect.objectContaining({ daemonID: instance.id }))
})

it('keeps separate instances recognizable when they share a name', async () => {
  const second = { ...instance, id: 'b357a99e-1b52-419e-a8d4-184211cb7a6f' }
  vi.mocked(api.listDaemons).mockResolvedValue({ data: [instance, second], next_cursor: null, summary, as_of: instance.as_of })
  const navigate = renderPage(null)
  expect(await screen.findByText('#4d383a')).toBeInTheDocument()
  expect(screen.getByText('#b357a9')).toBeInTheDocument()
  await userEvent.setup().click(screen.getByRole('button', { name: /#b357a9/ }))
  expect(navigate).toHaveBeenCalledWith(expect.objectContaining({ daemonID: second.id }))
})

it('shows stale work as a last report and keeps metadata behind technical details', async () => {
  const navigate = vi.fn()
  renderPage(instance.id, navigate)
  expect(await screen.findByRole('heading', { name: 'Office' })).toBeInTheDocument()
  expect(screen.getByText('No recent report')).toBeInTheDocument()
  expect(screen.getByRole('heading', { name: 'Work in the last report' })).toBeInTheDocument()
  expect(screen.getByText(/Claim response uncertain/)).toBeInTheDocument()
  await userEvent.click(screen.getByText('Instance events'))
  expect(await screen.findByText('Finished a dispatch')).toBeInTheDocument()
  expect(screen.getByText(/Task work.*Attempt 2.*Declined this work.*Outcome not confirmed.*2000 ms/)).toBeInTheDocument()
  expect(screen.getByText(instance.id)).not.toBeVisible()
  const user = userEvent.setup()
  await user.click(screen.getByText('Technical details'))
  expect(screen.getByText(instance.id)).toBeVisible()
  expect(screen.getByText('Paused admission')).toBeVisible()
  await user.click(screen.getAllByRole('button', { name: /Open related work/ })[0])
  expect(navigate).toHaveBeenCalledWith(expect.objectContaining({ workItemID: 'work-a', taskID: 'task-a' }))
})

it('states the event retention window when no retained activity is available', async () => {
  vi.mocked(api.listDaemonEvents).mockResolvedValue({ data: [], next_cursor: null })
  renderPage(instance.id)
  await userEvent.click(await screen.findByText('Instance events'))
  expect(await screen.findByText('No activity is available from the last 30 days.')).toBeInTheDocument()
  expect(screen.getByText('Activity records are retained for 30 days.')).toBeInTheDocument()
})

it('shows a fresh stopping instance as shutting down', async () => {
  vi.mocked(api.listDaemons).mockResolvedValue({ data: [{ ...instance, connectivity: 'reporting', lifecycle: 'stopping', health: 'healthy' }], next_cursor: null, summary, as_of: instance.as_of })
  renderPage(null)
  expect(await screen.findByText('Stopping')).toBeInTheDocument()
  expect(screen.getByText('Shutting down; no new work will be accepted.')).toBeInTheDocument()
})

it('does not describe an initial list failure as an empty result', async () => {
  vi.mocked(api.listDaemons).mockRejectedValue(new APIError(500, 'unavailable'))
  renderPage(null)
  expect(await screen.findByText('Kairos could not refresh these observations. The last received report may still be shown.')).toBeInTheDocument()
  expect(screen.queryByText('No Daemons have reported recently.')).not.toBeInTheDocument()
})

it('does not declare the present section empty while more pages remain', async () => {
  vi.mocked(api.listDaemons).mockResolvedValue({
    data: [{ ...instance, lifecycle: 'stopped', connectivity: 'stopped', stopped_at: instance.last_report_at }],
    next_cursor: 'next-page', summary, as_of: instance.as_of,
  })
  renderPage(null)
  expect(await screen.findByRole('button', { name: /Office/ })).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Load more' })).toBeInTheDocument()
  expect(screen.queryByText('No Daemons have reported recently.')).not.toBeInTheDocument()
})

it.each([
  [new APIError(404, 'not found'), 'This Daemon could not be found.'],
  [new APIError(500, 'unavailable'), 'Kairos could not refresh these observations. The last received report may still be shown.'],
])('classifies an initial detail error by status', async (error, message) => {
  vi.mocked(api.getDaemon).mockRejectedValue(error)
  renderPage(instance.id)
  expect(await screen.findByText(message)).toBeInTheDocument()
})

it('shows fresh work, slot usage, incidents and paused admission together', async () => {
  vi.mocked(api.listDaemons).mockResolvedValue({ data: [{ ...instance, connectivity: 'reporting' }], next_cursor: null, summary, as_of: instance.as_of })
  renderPage(null)
  const row = await screen.findByRole('button', { name: /Office/ })
  expect(row).toHaveTextContent('Draft')
  expect(row).toHaveTextContent('Paused admission')
  expect(row).toHaveTextContent('1 / 2')
  expect(row.querySelector('[data-label="Runs · 24h"]')).toHaveTextContent('5')
  expect(row.querySelector('[data-label="Incidents · 24h"]')).toHaveTextContent('2')
  expect(api.getDaemonHealth).not.toHaveBeenCalled()
})

it('switches health and history scope, inspects a bucket and loads the originating dispatch events only on expansion', async () => {
  const user = userEvent.setup()
  const older = 'ef123456-abcd-4222-a123-456789123456'
  vi.mocked(api.listDaemonRuns).mockImplementation(async (_, __, scope) => ({
    data: scope === 'agent' ? [{
      instance_id: older, result: 'applied', work_item_title: 'Old release', task_title: 'Check instructions',
      end: { sequence: 82, kind: 'dispatch_ended', candidate_kind: 'task', occurred_at: instance.last_report_at,
        received_at: instance.last_report_at, dispatch_id: 'previous', work_item_id: 'work-old', task_id: 'task-old', claim_id: 'claim-old',
        details: { outcome: 'work_item_failure', applied: true, duration_ms: 123000, attempts: 3 } },
    }] : [], next_cursor: null,
  }))
  const navigate = renderPage(instance.id)
  expect(await screen.findByText('No dispatch endings recorded.')).toBeVisible()
  expect(screen.getByText('Draft')).toBeVisible()
  expect(screen.getByText(/Elapsed at report 30s/)).toBeVisible()
  expect(screen.getByText('Invalid execution result')).toHaveTextContent('2')
  await user.click(screen.getByRole('button', { name: '7 days' }))
  await user.click(screen.getByRole('button', { name: /All instances/ }))
  const row = await screen.findByRole('button', { name: /Check instructions/ })
  expect(api.getDaemonHealth).toHaveBeenLastCalledWith(identity, instance.id, 'agent', '7d')
  expect(row).toHaveTextContent('2m 3s')
  expect(row).toHaveTextContent('Work failed')
  expect(row).not.toHaveTextContent('Execution incident')
  await user.click(screen.getByRole('button', { name: /Dispatches 5 · Incidents 2/ }))
  expect(screen.getByText(/Dispatches 5 · Incidents 2/)).toBeVisible()
  expect(api.listDaemonEvents).not.toHaveBeenCalled()
  await user.click(row)
  expect(await screen.findByText('Finished a dispatch')).toBeVisible()
  expect(api.listDaemonEvents).toHaveBeenCalledWith(identity, older, undefined, 'previous')
  await user.click(screen.getByRole('button', { name: /Open instance #ef1234/ }))
  expect(navigate).toHaveBeenCalledWith(expect.objectContaining({ daemonID: older }))
  await user.click(screen.getByRole('button', { name: 'This instance' }))
  expect(screen.queryByText('Check instructions')).not.toBeInTheDocument()
})

it('keeps the snapshot visible when history fails and warns about gaps from older instances', async () => {
  vi.mocked(api.listDaemonRuns).mockRejectedValue(new APIError(500, 'unavailable'))
  vi.mocked(api.getDaemonHealth).mockResolvedValue({ ...health, has_gaps: true })
  renderPage(instance.id)
  expect(await screen.findByText(/dropped events/)).toBeVisible()
  expect(await screen.findByRole('status')).toHaveTextContent(/could not refresh/)
  expect(screen.getByText('Draft')).toBeVisible()
  expect(screen.queryByText('No dispatch endings recorded.')).not.toBeInTheDocument()
})

it('counts a Daemon once if it stops and moves to a later page while loading', async () => {
  vi.mocked(api.listDaemons)
    .mockResolvedValueOnce({ data: [{ ...instance, connectivity: 'reporting' }], next_cursor: 'more', summary: { ...summary, reporting: 1, active_count: 1, slots: 2 }, as_of: instance.as_of })
    .mockResolvedValueOnce({ data: [{ ...instance, lifecycle: 'stopped', connectivity: 'stopped', stopped_at: instance.last_report_at }], next_cursor: null, summary: { ...summary, stopped: 1, stale: 0 }, as_of: instance.as_of })
  renderPage(null)
  await userEvent.click(await screen.findByRole('button', { name: 'Load more' }))
  expect(await screen.findByText('No Daemons have reported recently.')).toBeInTheDocument()
  expect(screen.getAllByRole('button', { name: /Office/ })).toHaveLength(1)
  expect(screen.getByRole('button', { name: 'Reporting 0' })).toBeVisible()
  expect(screen.getByText('Slots in use').nextElementSibling).toHaveTextContent('0 / 0')
})

it('shows fleet totals before loading later pages and filters the full scope on the server', async () => {
  const user = userEvent.setup()
  const counts = { ...summary, total: 73, reporting: 70, stopped: 2, paused: 0, incidents: 9, active_count: 13, slots: 80 }
  vi.mocked(api.listDaemons).mockImplementation(async (_, cursor, history, status) => ({
    data: status === 'paused' ? [] : [instance],
    next_cursor: status === 'incidents' && !cursor ? 'incidents-page-two' : null,
    summary: history ? { ...counts, total: 81, stopped: 10 } : counts,
    as_of: instance.as_of,
  }))
  renderPage(null)
  expect(await screen.findByRole('button', { name: 'All instances 73', pressed: true })).toBeVisible()
  expect(screen.getByText('13 / 80')).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'Incidents · 24h 9' }))
  await user.click(await screen.findByRole('button', { name: 'Load more' }))
  expect(api.listDaemons).toHaveBeenLastCalledWith(identity, 'incidents-page-two', false, 'incidents')
  await user.click(screen.getByRole('button', { name: 'Paused 0' }))
  expect(await screen.findByText('No Daemons match this filter.')).toBeVisible()
  expect(screen.queryByRole('button', { name: /Office/ })).not.toBeInTheDocument()
  expect(api.listDaemons).toHaveBeenLastCalledWith(identity, undefined, false, 'paused')
  await user.click(screen.getByRole('checkbox', { name: 'Include older instances (30+ days)' }))
  expect(await screen.findByRole('button', { name: 'All instances 81' })).toBeVisible()
  expect(api.listDaemons).toHaveBeenLastCalledWith(identity, undefined, true, 'paused')
  expect(screen.getByRole('button', { name: 'Paused 0', pressed: true })).toBeVisible()
})
