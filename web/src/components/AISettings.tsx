import { useEffect, useRef, useState, type FormEvent } from 'react'
import { api, apiPost, asApiError, type ApiError } from '../api/client'
import type { AILogin, AIOverride, AIProviderInfo, AISettings as Settings, AITestResult } from '../api/types'
import { Link } from './Link'
import { ErrorNote } from './Status'

const SETTING: Record<AIOverride['setting'], string> = {
  provider: 'the provider',
  model: 'the model',
  baseUrl: 'the server URL of ollama and compatible',
}

const KEY_PLACE: Record<NonNullable<AIProviderInfo['keyStore']>, string> = {
  keychain: "your system's keychain",
  file: 'a private file (no keychain is available, so it is not encrypted)',
}

/** Choose, set up and test who writes the summaries (ADR-0021). */
export function AISettings() {
  const [settings, setSettings] = useState<Settings>()
  const [error, setError] = useState<ApiError>()
  const [chosen, setChosen] = useState<string>()

  useEffect(() => {
    api<Settings>('ai')
      .then(setSettings)
      .catch((e: unknown) => setError(asApiError(e)))
  }, [])

  if (error) {
    return (
      <>
        <h1 className="settings-title">AI settings</h1>
        <ErrorNote error={error} />
      </>
    )
  }
  if (!settings) {
    return (
      <p className="status" role="status">
        Reading the AI settings…
      </p>
    )
  }
  const id = chosen ?? settings.selected ?? settings.default ?? settings.providers[0]?.id
  const provider = settings.providers.find((p) => p.id === id) ?? settings.providers[0]

  return (
    <article className="settings">
      <header>
        <h1 className="settings-title">AI settings</h1>
        <p className="settings-now">
          {settings.active ? (
            <>
              Summaries come from <strong>{settings.active.name}</strong>, model{' '}
              <span className="mono">{settings.active.model}</span>.
            </>
          ) : (
            <>AI summaries are off.</>
          )}
        </p>
        <p className="muted">
          Everything else in deplens works without AI. Nothing is sent to a model until you ask for a summary and see what
          goes in it. These settings are yours, kept in <span className="mono">{settings.configDir}</span>, never in the
          project.
        </p>
      </header>

      {settings.problem && (
        <div className="error" role="alert">
          <p>
            {settings.selected} cannot be used: {settings.problem}
          </p>
        </div>
      )}
      {settings.warning && (
        <div className="notice" role="status">
          <p>{settings.warning}</p>
        </div>
      )}
      {settings.overrides.length > 0 && (
        <div className="notice">
          <p>These win over what you save here, until you start deplens without them:</p>
          <ul>
            {settings.overrides.map((o) => (
              <li key={o.source}>
                <code>{o.source}</code> sets {SETTING[o.setting]} to <span className="mono">{o.value}</span>
              </li>
            ))}
          </ul>
        </div>
      )}

      <div className="settings-body">
        <ul className="providers" aria-label="Providers">
          {settings.providers.map((p) => (
            <li key={p.id}>
              <button type="button" aria-current={p.id === provider?.id || undefined} onClick={() => setChosen(p.id)}>
                <span>{p.label}</span>
                <span className="muted">
                  {[
                    p.id === settings.selected && 'in use',
                    p.saved && p.id !== settings.selected && 'saved',
                    p.envKey && 'key in environment',
                  ]
                    .filter(Boolean)
                    .join(', ')}
                </span>
              </button>
            </li>
          ))}
        </ul>
        {provider && (
          <ProviderForm
            // Another provider starts the form again, without the typed key.
            key={provider.id}
            provider={provider}
            settings={settings}
            onChange={(s) => {
              setSettings(s)
              setChosen(provider.id)
            }}
          />
        )}
      </div>

      <p>
        <Link to={{ view: 'overview' }}>Back to the overview</Link>
      </p>
    </article>
  )
}

type Result = { status: 'idle' } | { status: 'busy'; what: string } | { status: 'ok'; text: string } | { status: 'error'; error: ApiError }

function ProviderForm({
  provider: p,
  settings,
  onChange,
}: {
  provider: AIProviderInfo
  settings: Settings
  onChange: (s: Settings) => void
}) {
  const [model, setModel] = useState(p.model ?? '')
  const [baseUrl, setBaseUrl] = useState(p.baseUrl ?? '')
  const [key, setKey] = useState('')
  const [newAccount, setNewAccount] = useState(false)
  const [result, setResult] = useState<Result>({ status: 'idle' })
  const busy = result.status === 'busy'
  const chatgpt = p.id === 'chatgpt'
  // The saved key goes only to the server it was saved for.
  const keepsKey = Boolean(p.keyStore) && baseUrl.trim() === (p.baseUrl ?? '')

  // Follow what was saved, also by a browser sign-in or a sign-out.
  useEffect(() => setModel(p.model ?? ''), [p.model, p.saved])
  useEffect(() => setBaseUrl(p.baseUrl ?? ''), [p.baseUrl, p.saved])

  const run = async (what: string, request: () => Promise<string>) => {
    setResult({ status: 'busy', what })
    try {
      setResult({ status: 'ok', text: await request() })
    } catch (e) {
      setResult({ status: 'error', error: asApiError(e) })
    }
  }

  const save = (e: FormEvent) => {
    e.preventDefault()
    void run('Saving…', async () => {
      const next = await apiPost<Settings>('ai/save', { provider: p.id, model, baseUrl, key })
      setKey('')
      onChange(next)
      return 'Saved.'
    })
  }
  const use = () =>
    run('Switching…', async () => {
      onChange(await apiPost<Settings>('ai/use', { provider: p.id }))
      return 'This is now your default.'
    })
  const test = () =>
    run('Waiting for an answer…', async () => {
      const r = await apiPost<AITestResult>('ai/test', { provider: p.id })
      return `${r.name} answered with ${r.model}.`
    })
  const signOut = () =>
    run('Signing out…', async () => {
      onChange(await apiPost<Settings>('ai/logout', { provider: p.id }))
      return 'Forgotten, and its saved key deleted.'
    })

  const usable = p.saved || Boolean(p.envKey)

  return (
    <section className="provider-form" aria-labelledby="provider-name">
      <h2 id="provider-name">{p.label}</h2>
      <Explanation provider={p} />

      {p.envKey && (
        <p className="notice">
          <code>{p.envKey}</code> is set in the environment of deplens, and that key wins over a saved one
          {p.customUrl && '. It is sent to the server URL used here'}.
        </p>
      )}

      {p.browserLogin && (
        <BrowserSignIn
          provider={p}
          model={model}
          newAccount={newAccount}
          initial={settings.login}
          onDone={onChange}
        />
      )}
      {chatgpt && p.saved && (
        <label className="check">
          <input type="checkbox" checked={newAccount} onChange={(e) => setNewAccount(e.target.checked)} />
          Sign in with another account
        </label>
      )}

      <form onSubmit={save} autoComplete="off">
        {p.customUrl && (
          <label>
            Server URL
            <input
              type="url"
              value={baseUrl}
              onChange={(e) => setBaseUrl(e.target.value)}
              placeholder={p.defaultBaseUrl ?? 'https://host/v1'}
              required={!p.defaultBaseUrl}
              spellCheck={false}
            />
            <span className="muted">With a key, plain http is accepted only on this machine.</span>
          </label>
        )}
        <label>
          Model
          <input
            type="text"
            value={model}
            onChange={(e) => setModel(e.target.value)}
            placeholder={p.defaultModel ?? (chatgpt ? 'chosen when you sign in' : 'name of the model')}
            required={!p.defaultModel && !chatgpt}
            spellCheck={false}
          />
          {p.defaultModel && <span className="muted">Empty uses {p.defaultModel}.</span>}
        </label>
        {p.takesKey && (
          <label>
            {p.browserLogin ? 'Or paste a key' : p.keyOptional ? 'Key (optional)' : 'Key'}
            <input
              type="password"
              value={key}
              onChange={(e) => setKey(e.target.value)}
              placeholder={keepsKey ? 'saved; type to replace it' : ''}
              required={!p.keyOptional && !keepsKey}
              autoComplete="new-password"
              spellCheck={false}
            />
            <span className="muted">
              {p.keyStore && !keepsKey
                ? 'The saved key belongs to the previous URL and will be deleted.'
                : p.keyStore
                  ? `Saved in ${KEY_PLACE[p.keyStore]}. deplens never shows it again.`
                  : 'Kept in your system’s keychain. deplens never shows it again.'}
              {p.keyUrl && (
                <>
                  {' '}
                  <a href={p.keyUrl} target="_blank" rel="noreferrer noopener">
                    Create a key
                  </a>
                </>
              )}
            </span>
          </label>
        )}
        <div className="row-actions">
          {(!chatgpt || p.saved) && (
            <button type="submit" className="primary" disabled={busy}>
              Save and use
            </button>
          )}
          {usable && p.id !== settings.default && (
            <button type="button" className="quiet" onClick={() => void use()} disabled={busy}>
              Use as default
            </button>
          )}
          {usable && (
            <button type="button" className="quiet" onClick={() => void test()} disabled={busy}>
              Test
            </button>
          )}
          {p.saved && (
            <button type="button" className="quiet" onClick={() => void signOut()} disabled={busy}>
              Sign out
            </button>
          )}
        </div>
        {usable && <p className="muted">Test sends one tiny request with the saved settings; it uses your account.</p>}
      </form>

      {result.status === 'busy' && (
        <p className="status" role="status">
          {result.what}
        </p>
      )}
      {result.status === 'ok' && (
        <p className="settings-ok" role="status">
          {result.text}
        </p>
      )}
      {result.status === 'error' && <ErrorNote error={result.error} />}
    </section>
  )
}

function Explanation({ provider: p }: { provider: AIProviderInfo }) {
  switch (p.id) {
    case 'chatgpt':
      return (
        <p>
          Uses your ChatGPT plan, with no key.{' '}
          <a href="https://chatgpt.com/settings/usage" target="_blank" rel="noreferrer noopener">
            Manage usage
          </a>
        </p>
      )
    case 'openrouter':
      return <p>Sign in through the browser, or paste a key.</p>
    case 'anthropic':
      return (
        <p>
          Takes a key, or none: leave it empty to use the sign-in of Anthropic's own CLI (<code>ant auth login</code>).
        </p>
      )
    case 'ollama':
      return <p>Models that run on your machine. No key.</p>
    case 'compatible':
      return <p>Any server that speaks the OpenAI API.</p>
    default:
      return null
  }
}

/** Starts a sign-in and follows it until the browser comes back. */
function BrowserSignIn({
  provider: p,
  model,
  newAccount,
  initial,
  onDone,
}: {
  provider: AIProviderInfo
  model: string
  newAccount: boolean
  initial: AILogin
  onDone: (s: Settings) => void
}) {
  const [login, setLogin] = useState<AILogin>(
    initial.provider === p.id && initial.status === 'waiting' ? initial : { status: 'none' },
  )
  const [error, setError] = useState<ApiError>()
  const done = useRef(onDone)
  done.current = onDone

  useEffect(() => {
    if (login.status !== 'waiting') return
    let live = true
    const timer = setInterval(() => {
      api<AILogin>('ai/login')
        .then(async (next) => {
          if (!live || next.status === 'waiting') return
          live = false
          clearInterval(timer)
          setLogin(next)
          if (next.status === 'done') done.current(await api<Settings>('ai'))
        })
        .catch((e: unknown) => live && setError(asApiError(e)))
    }, 1000)
    return () => {
      live = false
      clearInterval(timer)
    }
  }, [login.status])

  const send = async (path: string, body: unknown) => {
    setError(undefined)
    try {
      setLogin(await apiPost<AILogin>(path, body))
    } catch (e) {
      setError(asApiError(e))
    }
  }
  const name = p.id === 'chatgpt' ? 'ChatGPT' : 'OpenRouter'

  return (
    <div className="sign-in" aria-live="polite">
      {login.status === 'waiting' ? (
        <>
          <p>
            Waiting for you to approve deplens in the browser.{' '}
            {login.url && (
              <a href={login.url} target="_blank" rel="noreferrer noopener">
                Open the sign-in page
              </a>
            )}
          </p>
          <button type="button" className="quiet" onClick={() => void send('ai/login/cancel', {})}>
            Cancel
          </button>
        </>
      ) : (
        <button type="button" className="primary" onClick={() => void send('ai/login', { provider: p.id, model, newAccount })}>
          {p.saved ? `Sign in to ${name} again` : `Sign in with ${name}`}
        </button>
      )}
      {login.status === 'error' && (
        <div className="error" role="alert">
          <p>{login.error}</p>
        </div>
      )}
      {error && <ErrorNote error={error} />}
    </div>
  )
}
