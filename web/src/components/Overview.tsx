import { useEffect, useState } from 'react'
import { api, asApiError, useApi, type ApiError } from '../api/client'
import type { DeprecatedItem, DriftItem, DuplicateItem, Overview as OverviewData, PeerIssue, UndeclaredItem, VulnerabilityReport, VulnerableItem } from '../api/types'
import { Resolving, usePlanStart } from './Change'
import { InstallMap } from './InstallMap'
import { KindMark } from './kinds'
import { Link, PackageLink } from './Link'
import { ErrorNote, Loading } from './Status'
import { useEcosystem } from '../ecosystem'

function plural(n: number, one: string, many: string) {
  return `${n} ${n === 1 ? one : many}`
}

/** The landing view shows what is installed, then what is wrong with it (ADR-0009). */
export function Overview({ overview }: { overview: OverviewData }) {
  const c = overview.counts
  // The overview is read once, usually while the check still runs: the live
  // report says what to show.
  const source = overview.vulnerabilities.source
  const { report, error } = useVulnerabilities(source !== 'off')
  const status = source === 'off' ? 'off' : error ? 'error' : (report?.status ?? overview.vulnerabilities.status)
  const vulnerable = report && report.status !== 'checking' ? report.items.length : c.vulnerable
  const unchecked = status === 'checking' ? 'Checking for vulnerabilities…' : status !== 'off' && status !== 'ok' ? 'Vulnerabilities not fully checked.' : null
  const findings = [
    { id: 'vulnerable', count: vulnerable, label: 'Vulnerable packages' },
    { id: 'peers', count: c.peers, label: 'Broken peers' },
    { id: 'undeclared', count: c.undeclared, label: 'Undeclared imports' },
    { id: 'drift', count: c.drift, label: 'Version drift' },
    { id: 'deprecated', count: c.deprecated, label: 'Deprecated' },
    { id: 'duplicates', count: c.duplicates, label: 'Installed twice or more' },
  ].filter((f) => f.count > 0)
  const { peers, code, deprecations } = overview.capabilities
  const clean = [peers && 'broken peers', code && 'undeclared imports', 'version drift', deprecations && 'deprecations'].filter(Boolean).join(', ')

  return (
    <div className="overview">
      <InstallMap overview={overview} />
      <div className="page findings">
        <nav className="findings-index" aria-label="Findings">
          <h2>{findings.length > 0 ? 'Needs attention' : (unchecked ?? 'Nothing needs attention.')}</h2>
          {findings.length > 0 && (
            <ul>
              {findings.map((f) => (
                <li key={f.id}>
                  <a href={`#${f.id}`}>
                    <span className="findings-count">{f.count}</span>
                    {f.label}
                  </a>
                </li>
              ))}
            </ul>
          )}
        </nav>
        <div className="findings-list">
          {findings.length === 0 && <p className="muted">No {clean} or duplicates. Search for a package to see why it is installed.</p>}
          {status !== 'off' && (vulnerable !== 0 || status !== 'ok') && <VulnerableSection report={report} error={error} />}
          {c.peers > 0 && <PeersSection />}
          {c.undeclared > 0 && <UndeclaredSection />}
          {c.drift > 0 && <DriftSection />}
          {c.deprecated > 0 && <DeprecatedSection />}
          {c.duplicates > 0 && <DuplicatesSection />}
        </div>
      </div>
    </div>
  )
}

function Section({ id, title, intro, children }: { id: string; title: string; intro: string; children: React.ReactNode }) {
  return (
    <section id={id} className="problem" aria-labelledby={`${id}-title`}>
      <h2 id={`${id}-title`}>{title}</h2>
      <p className="intro">{intro}</p>
      {children}
    </section>
  )
}

function DriftSection() {
  const { operations } = useEcosystem().capabilities
  const res = useApi<DriftItem[]>('drift')
  const { start, pending, error } = usePlanStart()
  return (
    <Section id="drift" title="Version drift" intro="Workspaces depend directly on different versions of the same package. Aligning them removes duplicates and surprises between apps.">
      {pending && <Resolving what={pending} />}
      {error && <ErrorNote error={error} />}
      {res.status === 'loading' && <Loading />}
      {res.status === 'error' && <ErrorNote error={res.error} />}
      {res.status === 'ready' && (
        <table>
          <thead>
            <tr>
              <th scope="col">Package</th>
              <th scope="col">Workspace</th>
              <th scope="col">Resolved</th>
              <th scope="col">Requested</th>
            </tr>
          </thead>
          <tbody>
            {res.data.map((d) =>
              d.usages.map((u, i) => (
                <tr key={d.name + u.workspace + u.kind + u.version} className={i === 0 ? 'group-start' : ''}>
                  {i === 0 && (
                    <th scope="row" rowSpan={d.usages.length}>
                      <Link to={{ view: 'package', name: d.name }} className="pkg">
                        {d.name}
                      </Link>
                      <span className="row-actions">
                        {operations.includes('align') && (
                          <button type="button" className="quiet" disabled={pending !== null} onClick={() => void start({ kind: 'align', package: d.name }, `the alignment of ${d.name}`)}>
                            Align
                          </button>
                        )}
                        {operations.includes('catalog') && (
                          <button type="button" className="quiet" disabled={pending !== null} onClick={() => void start({ kind: 'catalog', package: d.name }, `the move of ${d.name} to the catalog`)}>
                            Move to catalog
                          </button>
                        )}
                      </span>
                    </th>
                  )}
                  <td>
                    <KindMark kind={u.kind} /> {u.workspace}
                  </td>
                  <td className="mono">{u.version}</td>
                  <td className="mono muted">{u.specifier}</td>
                </tr>
              )),
            )}
          </tbody>
        </table>
      )}
    </Section>
  )
}

function PeersSection() {
  const res = useApi<PeerIssue[]>('peers')
  return (
    <Section id="peers" title="Broken peer requirements" intro="A package expects its host to provide a peer in a given range, but the installed version is outside it or missing.">
      {res.status === 'loading' && <Loading />}
      {res.status === 'error' && <ErrorNote error={res.error} />}
      {res.status === 'ready' && (
        <table>
          <thead>
            <tr>
              <th scope="col">Package</th>
              <th scope="col">Needs</th>
              <th scope="col">Has</th>
              <th scope="col">Pulled in by</th>
            </tr>
          </thead>
          <tbody>
            {res.data.map((p) => (
              <tr key={p.package + p.peer}>
                <th scope="row">
                  <PackageLink label={p.package} />
                </th>
                <td className="mono">
                  {p.peer} {p.range}
                  {p.optional && <span className="muted"> (optional)</span>}
                </td>
                <td className="mono bad">{p.kind === 'missing' ? 'missing' : p.found}</td>
                <td>{p.dependents.join(', ')}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </Section>
  )
}

function UndeclaredSection() {
  const { manifest } = useEcosystem().ecosystem
  const res = useApi<UndeclaredItem[]>('undeclared')
  return (
    <Section id="undeclared" title="Imported but not declared" intro={`Code imports a package its workspace's ${manifest} does not list. It works only while another package happens to bring it in, and breaks on a clean or stricter install.`}>
      {res.status === 'loading' && <Loading />}
      {res.status === 'error' && <ErrorNote error={res.error} />}
      {res.status === 'ready' && (
        <table>
          <thead>
            <tr>
              <th scope="col">Workspace</th>
              <th scope="col">Package</th>
              <th scope="col">First import</th>
              <th scope="col">Installed</th>
            </tr>
          </thead>
          <tbody>
            {res.data.map((u) => (
              <tr key={u.workspace + u.package}>
                <th scope="row">{u.workspace}</th>
                <td>
                  {u.installed ? (
                    <Link to={{ view: 'package', name: u.package }} className="pkg">
                      {u.package}
                    </Link>
                  ) : (
                    <span className="pkg">{u.package}</span>
                  )}
                </td>
                <td className="mono">
                  {u.file}:{u.line}
                  {u.files > 1 && <span className="muted"> and {plural(u.files - 1, 'other file', 'other files')}</span>}
                </td>
                <td className={u.installed ? '' : 'bad'}>{u.installed ? 'for another package; works only if hoisted' : 'no: the import fails'}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </Section>
  )
}

function DuplicatesSection() {
  const { ecosystem, capabilities } = useEcosystem()
  const { peers } = capabilities
  const res = useApi<DuplicateItem[]>('duplicates')
  return (
    <Section id="duplicates" title="Installed more than once" intro={`${ecosystem.duplicateNote ?? `Several versions of one package${peers ? ', or several copies of one version resolved with different peers' : ''}.`} Open one to see who pulls each copy in.`}>
      {res.status === 'loading' && <Loading />}
      {res.status === 'error' && <ErrorNote error={res.error} />}
      {res.status === 'ready' && (
        <ul className="dupes">
          {res.data.map((d) => (
            <li key={d.name}>
              <Link to={{ view: 'package', name: d.name }} className="pkg">
                {d.name}
              </Link>
              <span className="versions">
                {d.versions.map((v) => (
                  <span key={v.version} className="version">
                    {v.version}
                    {v.instances > 1 && <span className="muted"> ×{v.instances}</span>}
                  </span>
                ))}
              </span>
            </li>
          ))}
        </ul>
      )}
    </Section>
  )
}

function DeprecatedSection() {
  const res = useApi<DeprecatedItem[]>('deprecated')
  return (
    <Section id="deprecated" title="Deprecated" intro="The registry marks these versions as deprecated. The message comes from the package author.">
      {res.status === 'loading' && <Loading />}
      {res.status === 'error' && <ErrorNote error={res.error} />}
      {res.status === 'ready' && (
        <ul className="deprecated">
          {res.data.map((d) => (
            <li key={d.name + d.version}>
              <PackageLink label={`${d.name}@${d.version}`} />
              <p>{d.message}</p>
              <p className="muted">Pulled in by {d.dependents.join(', ')}</p>
            </li>
          ))}
        </ul>
      )}
    </Section>
  )
}

const severityOrder = ['critical', 'high', 'medium', 'low', 'unknown'] as const
const sourceName = { osv: 'OSV.dev', snyk: 'Snyk', off: '' } as const

/** Polls GET /api/vulnerabilities while the check runs in the background. */
function useVulnerabilities(enabled: boolean): { report: VulnerabilityReport | null; error: ApiError | null } {
  const [report, setReport] = useState<VulnerabilityReport | null>(null)
  const [error, setError] = useState<ApiError | null>(null)
  useEffect(() => {
    if (!enabled) return
    let live = true
    let timer: number | undefined
    const load = () => {
      api<VulnerabilityReport>('vulnerabilities')
        .then((r) => {
          if (!live) return
          setReport(r)
          if (r.status === 'checking') timer = window.setTimeout(load, 3000)
        })
        .catch((e: unknown) => live && setError(asApiError(e)))
    }
    load()
    return () => {
      live = false
      window.clearTimeout(timer)
    }
  }, [enabled])
  return { report, error }
}

function VulnerableSection({ report, error }: ReturnType<typeof useVulnerabilities>) {
  const { operations } = useEcosystem().capabilities
  const plan = usePlanStart()
  const from = report ? sourceName[report.source] : 'OSV.dev'
  return (
    <Section
      id="vulnerable"
      title="Vulnerable packages"
      intro={`Installed versions with published security advisories, from ${from}. Only package names and versions were sent to look them up, never your code.`}
    >
      {plan.pending && <Resolving what={plan.pending} />}
      {plan.error && <ErrorNote error={plan.error} />}
      {error && <ErrorNote error={error} />}
      {!report && !error && <Loading />}
      {report?.status === 'checking' && <p className="muted">Checking {from}…</p>}
      {(report?.status === 'offline' || report?.status === 'error') && <p className="vuln-note">Not checked: {report.error || `${from} could not be reached`}.</p>}
      {report?.status === 'partial' && (
        <p className="vuln-note">
          {report.unchecked > 0 ? `${plural(report.unchecked, 'package version was', 'package versions were')} not checked` : 'The check is incomplete'}: {report.error}
        </p>
      )}
      {report && report.status !== 'checking' && report.items.length === 0 && report.checked > 0 && report.status !== 'offline' && report.status !== 'error' && (
        <p className="muted">No known vulnerabilities in {plural(report.checked, 'package version', 'package versions')}.</p>
      )}
      {report && report.items.length > 0 && (
        <ul className="vulnerable">
          {report.items.map((it) => (
            <VulnerableEntry key={it.name + it.version} item={it} canUpdate={operations.includes('update')} start={plan.start} busy={plan.pending !== null} />
          ))}
        </ul>
      )}
    </Section>
  )
}

function VulnerableEntry({
  item,
  canUpdate,
  start,
  busy,
}: {
  item: VulnerableItem
  canUpdate: boolean
  start: ReturnType<typeof usePlanStart>['start']
  busy: boolean
}) {
  const advisories = [...item.advisories].sort((a, b) => severityOrder.indexOf(a.severity) - severityOrder.indexOf(b.severity))
  return (
    <li>
      <div className="vuln-head">
        <span className={`severity severity-${item.severity}`}>{item.severity}</span>
        <PackageLink label={`${item.name}@${item.version}`} />
        {item.fixed ? (
          <span className="muted">{item.fixesAll ? `fixed in ${item.fixed}` : `${item.fixed} fixes some; others have no fix yet`}</span>
        ) : (
          <span className="muted">no fixed version known</span>
        )}
        <span className="row-actions">
          {item.fix && (
            <button type="button" className="quiet" disabled={busy} onClick={() => void start(item.fix!, `the update of ${item.name} to ${item.fix!.spec}`)}>
              Plan update to {item.fixed}
            </button>
          )}
          {!item.direct &&
            canUpdate &&
            item.via.slice(0, 3).map((v) => (
              <button key={v} type="button" className="quiet" disabled={busy} onClick={() => void start({ kind: 'update', package: v }, `the update of ${v} to its latest version`)}>
                Plan update of {v}
              </button>
            ))}
        </span>
      </div>
      <ul className="advisories">
        {advisories.map((a) => (
          <li key={a.id}>
            <span className={`severity severity-${a.severity}`}>{a.severity}</span>{' '}
            <a href={a.url} target="_blank" rel="noreferrer noopener" className="mono">
              {a.id}
            </a>
            {a.aliases.length > 0 && <span className="muted mono"> {a.aliases.join(', ')}</span>} {a.summary}
            {a.fixed && <span className="muted"> (fixed in {a.fixed})</span>}
          </li>
        ))}
      </ul>
      <p className="muted">
        Used by {item.workspaces.join(', ') || 'no workspace'}
        {!item.direct && item.via.length > 0 && <> · brought in by {item.via.join(', ')}</>}
      </p>
    </li>
  )
}
