import { useApi } from '../api/client'
import type { DeprecatedItem, DriftItem, DuplicateItem, Overview as OverviewData, PeerIssue, UndeclaredItem } from '../api/types'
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
  const findings = [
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
          <h2>{findings.length === 0 ? 'Nothing needs attention.' : 'Needs attention'}</h2>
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
