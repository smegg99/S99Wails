// frontendgen/tests/logBridge.spec.ts
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { installFrontendLogBridge } from '../assets/logBridge'

const messages = { error: 'window error', rejection: 'unhandled rejection' }

describe('installFrontendLogBridge', () => {
  const sink = { LogError: vi.fn(), LogWarn: vi.fn() }
  let uninstall: () => void

  beforeEach(() => {
    vi.stubGlobal('_wails', {})
    uninstall = installFrontendLogBridge(sink, messages)
  })

  afterEach(() => {
    uninstall()
    vi.unstubAllGlobals()
    vi.clearAllMocks()
  })

  function fail(message: string) {
    window.dispatchEvent(new ErrorEvent('error', { message, filename: 'app.js', lineno: 4, colno: 2 }))
  }

  it('sends an uncaught error with its place', () => {
    fail('x is not a function')
    expect(sink.LogError).toHaveBeenCalledExactlyOnceWith(messages.error, {
      detail: 'x is not a function', source: 'app.js', line: 4, column: 2, stack: undefined,
    })
  })

  it('leaves out a resize that the browser finishes in the next frame', () => {
    fail('ResizeObserver loop completed with undelivered notifications.')
    fail('ResizeObserver loop limit exceeded')
    expect(sink.LogError).not.toHaveBeenCalled()
  })

  it('sends nothing after it was uninstalled', () => {
    uninstall()
    fail('late')
    expect(sink.LogError).not.toHaveBeenCalled()
  })
})
