// @vitest-environment jsdom

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api, authenticationRequiredEvent, clearBearerToken, configureAuthenticationMode, saveBearerToken, tokenStorageUnavailableEvent, TokenStorageError } from './api'
import type { Identity } from './types'

const trustedIdentity: Identity = { id: 'local-human', kind: 'human', role: '' }

beforeEach(() => configureAuthenticationMode('authenticated'))

afterEach(() => {
  clearBearerToken()
  configureAuthenticationMode('trusted')
  vi.restoreAllMocks()
})

describe('API authentication transport', () => {
  it.each(['preview', 'download'])('authenticates Artifact %s through the existing content endpoint', async action => {
    saveBearerToken('identity-secret')
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response('Artifact text'))
    const controller = new AbortController()
    const result = action === 'preview'
      ? await api.previewArtifact(trustedIdentity, 'draft/id', controller.signal)
      : await api.downloadArtifact(trustedIdentity, 'draft/id')
    expect(typeof result === 'string' ? result : await result.text()).toBe('Artifact text')
    expect(fetchMock.mock.calls[0][0]).toBe('/api/v1/artifacts/draft%2Fid/content')
    const headers = new Headers(fetchMock.mock.calls[0][1]?.headers)
    expect(headers.get('Authorization')).toBe('Bearer identity-secret')
    expect(headers.has('X-Kairos-Actor-Id')).toBe(false)
    if (action === 'preview') expect(fetchMock.mock.calls[0][1]?.signal).toBe(controller.signal)
  })

  it('does not interpret rejected preview responses as artifact text', async () => {
    const response = new Response('Access denied', { status: 403 })
    const read = vi.spyOn(response.body!, 'getReader')
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(response)
    await expect(api.previewArtifact(trustedIdentity, 'artifact', new AbortController().signal)).rejects.toMatchObject({ status: 403 })
    expect(read).not.toHaveBeenCalled()
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })

  it('uses the ordinary expired-session handling for previews', async () => {
    saveBearerToken('expired-token')
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response('Unauthenticated', { status: 401 }))
    const required = vi.fn()
    window.addEventListener(authenticationRequiredEvent, required)
    try {
      await expect(api.previewArtifact(trustedIdentity, 'artifact', new AbortController().signal)).rejects.toMatchObject({ status: 401 })
      expect(required).toHaveBeenCalledTimes(1)
    } finally { window.removeEventListener(authenticationRequiredEvent, required) }
  })

  it('releases a Claim successfully when the server returns 204 without a JSON body', async () => {
    saveBearerToken('identity-secret')
    const response = new Response(null, { status: 204 })
    const json = vi.spyOn(response, 'json')
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(response)

    await expect(api.releaseClaim(trustedIdentity, 'task-1', 'claim-1')).resolves.toBeUndefined()

    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(fetchMock.mock.calls[0][0]).toBe('/api/v1/tasks/task-1/claims/claim-1')
    expect(fetchMock.mock.calls[0][1]?.method).toBe('DELETE')
    expect(new Headers(fetchMock.mock.calls[0][1]?.headers).get('Authorization')).toBe('Bearer identity-secret')
    expect(json).not.toHaveBeenCalled()
  })

  it('still reports a rejected Claim release as an API error', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(JSON.stringify({ error: { message: 'Claim is no longer active' } }), { status: 409 }))
    await expect(api.releaseClaim(trustedIdentity, 'task-1', 'claim-1')).rejects.toMatchObject({ status: 409, message: 'Claim is no longer active' })
  })

  it('uses the session Token instead of trusted actor headers', async () => {
    saveBearerToken('identity-secret')
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(JSON.stringify({ data: [] }), {
      status: 200, headers: { 'Content-Type': 'application/json' },
    }))

    await api.listWorkItems(trustedIdentity)

    const headers = new Headers(fetchMock.mock.calls[0][1]?.headers)
    expect(headers.get('Authorization')).toBe('Bearer identity-secret')
    expect(headers.has('X-Kairos-Actor-Id')).toBe(false)
    expect(headers.has('X-Kairos-Actor-Kind')).toBe(false)
  })

  it('keeps authentication-mode discovery public', async () => {
    saveBearerToken('identity-secret')
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(JSON.stringify({ data: { mode: 'authenticated' } }), {
      status: 200, headers: { 'Content-Type': 'application/json' },
    }))

    await api.getAuthenticationConfig()

    const headers = new Headers(fetchMock.mock.calls[0][1]?.headers)
    expect(headers.has('Authorization')).toBe(false)
  })

  it('encodes Definition pagination parameters', async () => {
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(JSON.stringify({ data: [], next_cursor: null }), {
      status: 200, headers: { 'Content-Type': 'application/json' },
    }))

    await api.listWorkflowDefinitions(trustedIdentity, 'next page', { limit: 1 })

    expect(fetchMock.mock.calls[0][0]).toBe('/api/v1/definitions/workflows?cursor=next+page&limit=1')
  })

  it('uses ID-scoped Definition version routes and omits the path ID from JSON', async () => {
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockImplementation(async () => new Response(JSON.stringify({ data: {} }), {
      status: 201, headers: { 'Content-Type': 'application/json' },
    }))

    await api.createDefinition(trustedIdentity, {
      id: 'release/board', name: 'Release', description: '', agent_instructions: '', suggested_tags: [],
    })

    expect(fetchMock.mock.calls[0][0]).toBe('/api/v1/definitions/blackboards/release%2Fboard/versions')
    expect(new Headers(fetchMock.mock.calls[0][1]?.headers).has('Idempotency-Key')).toBe(false)
    expect(JSON.parse(String(fetchMock.mock.calls[0][1]?.body))).toEqual({
      name: 'Release', description: '', agent_instructions: '', suggested_tags: [],
    })

    await api.createDefinition(trustedIdentity, {
      id: 'release/board', base_version: 2, name: 'Release v3', description: '', agent_instructions: '', suggested_tags: [],
    })
    expect(JSON.parse(String(fetchMock.mock.calls[1][1]?.body))).toEqual({
      base_version: 2, name: 'Release v3', description: '', agent_instructions: '', suggested_tags: [],
    })
  })

  it('reuses a creation key after a lost response and clears it after success', async () => {
    configureAuthenticationMode('trusted')
    const response = () => new Response(JSON.stringify({ data: { id: 'work-item' } }), {
      status: 201, headers: { 'Content-Type': 'application/json' },
    })
    const fetchMock = vi.spyOn(globalThis, 'fetch')
      .mockRejectedValueOnce(new TypeError('network response lost'))
      .mockResolvedValueOnce(response())
      .mockResolvedValueOnce(response())
    const input = {
      definition_id: 'engineering', mode: 'blackboard' as const, title: 'Retry creation',
      goal: 'Verify stable key reuse', context: '', constraints: '', acceptance_criteria: '',
      acceptance_mode: 'none' as const, tags: [],
    }

    await expect(api.createWorkItem(trustedIdentity, input)).rejects.toThrow('network response lost')
    await api.createWorkItem(trustedIdentity, input)
    await api.createWorkItem(trustedIdentity, input)

    const keys = fetchMock.mock.calls.map(call => new Headers(call[1]?.headers).get('Idempotency-Key'))
    expect(keys[0]).toBeTruthy()
    expect(keys[1]).toBe(keys[0])
    expect(keys[2]).not.toBe(keys[1])
  })

  it('preserves multipart keys across retries and separates different files with the same name', async () => {
    configureAuthenticationMode('trusted')
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockRejectedValue(new TypeError('lost response'))
    const input = {
      definition_id: 'engineering', mode: 'blackboard' as const, title: 'Brief', goal: 'Use inputs',
      context: '', constraints: '', acceptance_criteria: '', acceptance_mode: 'none' as const, tags: [],
      inputs: [{ name: 'brief', file: new File(['abc'], 'brief.txt') }, { name: 'ref', uri: 'urn:test' }],
    }
    await expect(api.createWorkItem(trustedIdentity, input)).rejects.toThrow('lost response')
    await expect(api.createWorkItem(trustedIdentity, input)).rejects.toThrow('lost response')
    input.inputs[0].file = new File(['xyz'], 'brief.txt')
    await expect(api.createWorkItem(trustedIdentity, input)).rejects.toThrow('lost response')
    const keys = fetchMock.mock.calls.map(call => new Headers(call[1]?.headers).get('Idempotency-Key'))
    expect(keys[0]).toBeTruthy()
    expect(keys[1]).toBe(keys[0])
    expect(keys[2]).not.toBe(keys[1])
    const body = fetchMock.mock.calls[0][1]!.body as FormData
    expect(JSON.parse(String(body.get('work_item'))).inputs).toEqual([{ name: 'brief', file: 'file0' }, { name: 'ref', uri: 'urn:test' }])
    expect((body.get('file0') as File).size).toBe(3)
  })

  it('encodes repeated WorkItem status filters with its cursor', async () => {
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(JSON.stringify({ data: [], next_cursor: null }), {
      status: 200, headers: { 'Content-Type': 'application/json' },
    }))

    await api.listWorkItems(trustedIdentity, 'active-page', { statuses: ['open', 'awaiting_human_acceptance'] })

    expect(fetchMock.mock.calls[0][0]).toBe('/api/v1/work-items?cursor=active-page&status=open&status=awaiting_human_acceptance')
  })

  it('does not access Token storage in Trusted Mode', async () => {
    configureAuthenticationMode('trusted')
    const originalGetItem = Storage.prototype.getItem
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(function (this: Storage, key) {
      if (this === sessionStorage) throw new DOMException('Access denied', 'SecurityError')
      return originalGetItem.call(this, key)
    })
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(JSON.stringify({ data: [] }), {
      status: 200, headers: { 'Content-Type': 'application/json' },
    }))

    await api.listWorkItems(trustedIdentity)

    const headers = new Headers(fetchMock.mock.calls[0][1]?.headers)
    expect(headers.get('X-Kairos-Actor-Id')).toBe('local-human')
    expect(headers.has('Authorization')).toBe(false)
  })

  it('reports Token storage failures from work requests', async () => {
    const originalGetItem = Storage.prototype.getItem
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(function (this: Storage, key) {
      if (this === sessionStorage) throw new DOMException('Access denied', 'SecurityError')
      return originalGetItem.call(this, key)
    })
    const storageUnavailable = vi.fn()
    window.addEventListener(tokenStorageUnavailableEvent, storageUnavailable, { once: true })

    await expect(api.listWorkItems(trustedIdentity)).rejects.toBeInstanceOf(TokenStorageError)

    expect(storageUnavailable).toHaveBeenCalledTimes(1)
  })

  it('reports a rejected authenticated request to the application gate', async () => {
    saveBearerToken('revoked-secret')
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(JSON.stringify({ error: { message: 'unauthenticated' } }), {
      status: 401, headers: { 'Content-Type': 'application/json' },
    }))
    const authenticationRequired = vi.fn()
    window.addEventListener(authenticationRequiredEvent, authenticationRequired, { once: true })

    await expect(api.listWorkItems(trustedIdentity)).rejects.toMatchObject({ status: 401 })

    expect(authenticationRequired).toHaveBeenCalledTimes(1)
  })

  it('ignores a late 401 from a superseded Token', async () => {
    saveBearerToken('old-secret')
    let resolveResponse: (response: Response) => void = () => undefined
    vi.spyOn(globalThis, 'fetch').mockReturnValue(new Promise(resolve => { resolveResponse = resolve }))
    const authenticationRequired = vi.fn()
    window.addEventListener(authenticationRequiredEvent, authenticationRequired, { once: true })

    const request = api.listWorkItems(trustedIdentity)
    saveBearerToken('new-secret')
    resolveResponse(new Response(JSON.stringify({ error: { message: 'unauthenticated' } }), {
      status: 401, headers: { 'Content-Type': 'application/json' },
    }))

    await expect(request).rejects.toMatchObject({ status: 401 })
    expect(authenticationRequired).not.toHaveBeenCalled()
    window.removeEventListener(authenticationRequiredEvent, authenticationRequired)
  })
})


describe('Workflow recovery transport', () => {
  it('uses the continue route and per-node instance limit field', async () => {
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(JSON.stringify({ data: {} }), { status: 200 }))
    await api.continueWorkflow(trustedIdentity, 'work-1', 7, 20, 'Decision made')
    expect(fetchMock.mock.calls[0][0]).toBe('/api/v1/work-items/work-1/continue')
    expect(fetchMock.mock.calls[0][1]?.method).toBe('POST')
    expect(JSON.parse(String(fetchMock.mock.calls[0][1]?.body))).toEqual({ version: 7, max_task_instances_per_node: 20, instructions: 'Decision made' })
  })

  it('uses start-over with an idempotency key', async () => {
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(JSON.stringify({ data: {} }), { status: 201 }))
    await api.startOverWorkflow(trustedIdentity, 'work-1', 7, 'Reuse existing PR')
    expect(fetchMock.mock.calls[0][0]).toBe('/api/v1/work-items/work-1/start-over')
    expect(fetchMock.mock.calls[0][1]?.method).toBe('POST')
    expect(JSON.parse(String(fetchMock.mock.calls[0][1]?.body))).toEqual({ version: 7, instructions: 'Reuse existing PR' })
    expect(new Headers(fetchMock.mock.calls[0][1]?.headers).get('Idempotency-Key')).toBeTruthy()
  })
})
