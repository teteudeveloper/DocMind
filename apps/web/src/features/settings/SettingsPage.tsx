import { useCallback, useEffect, useState } from 'react'
import type { Api } from '../../shared/api/client'
import { useDefaultServer } from '../../shared/hooks/useDefaultServer'
import { formatBytes } from '../../shared/lib/format'
import { friendlyError } from '../../shared/lib/errors'
import type { KnowledgeBase, Usage } from '../../shared/api/types'
import type { Preferences, TextSize } from '../../shared/hooks/useTheme'
import ConnectionForm from '../auth/ConnectionForm'
import { THEME_OPTIONS } from '../../app/layout/ThemeMenu'
import { Alert, Button, Card, CardHead, Field, Icon, Modal, PageHead, ProgressBar, Segmented } from '../../shared/ui'
import { useToast } from '../../shared/ui/Toast'
import type { Credentials } from '../auth/credentials'

const TEXT_OPTIONS: { value: TextSize; label: string }[] = [
  { value: 'md', label: 'Normal' },
  { value: 'lg', label: 'Grande' },
  { value: 'xl', label: 'Muito grande' },
]

function Meter({ label, value, max, fmt = (n: number) => n.toLocaleString('pt-BR') }: { label: string; value: number; max: number | null; fmt?: (n: number) => string }) {
  return (
    <div className="meter">
      <span className="meter-label">{label}</span>
      <span className="meter-value"><b>{fmt(value)}</b>{max != null && <span className="small muted"> de {fmt(max)}</span>}</span>
      {max != null && <ProgressBar value={(value / max) * 100} label={label} />}
    </div>
  )
}

interface Props {
  api: Api
  kb: KnowledgeBase | null
  prefs: Preferences
  cred: Credentials
  onDisconnect: () => void
}

type Secret = 'server' | 'key'

function SecretRow({ icon, label, value, shown, onToggle, onEdit }: { icon: string; label: string; value: string; shown: boolean; onToggle: () => void; onEdit: () => void }) {
  return (
    <div className="secret-row">
      <span className="secret-ico"><Icon name={icon} /></span>
      <div className="secret-main">
        <span className="secret-label">{label}</span>
        <span className={shown ? 'secret-value mono' : 'secret-value masked'}>{shown ? value : '•'.repeat(18)}</span>
      </div>
      <button type="button" className="icon-btn sm" onClick={onToggle} aria-label={`${shown ? 'Ocultar' : 'Exibir'} ${label.toLowerCase()}`} title={shown ? 'Ocultar' : 'Exibir'}>
        <Icon name={shown ? 'eye-off-line' : 'eye-line'} />
      </button>
      <button type="button" className="icon-btn sm" onClick={onEdit} aria-label={`Editar ${label.toLowerCase()}`} title="Editar">
        <Icon name="pencil-line" />
      </button>
    </div>
  )
}

export default function SettingsPage({ api, prefs, cred, onDisconnect }: Props) {
  const toast = useToast()
  const apiKey = cred.apiKey
  // Senha confirmada vale enquanto a página estiver aberta; nada disso é salvo.
  const [unlocked, setUnlocked] = useState(false)
  const defaultServer = useDefaultServer()
  const [shown, setShown] = useState<Record<Secret, boolean>>({ server: false, key: false })
  const [asking, setAsking] = useState<Secret | null>(null)
  const [pw, setPw] = useState('')
  const [pwError, setPwError] = useState<string | null>(null)
  const [changing, setChanging] = useState<Secret | null>(null)

  const toggle = (s: Secret) => {
    if (shown[s] || unlocked) return setShown((v) => ({ ...v, [s]: !v[s] }))
    setPw('')
    setPwError(null)
    setAsking(s)
  }
  const unlock = (e: { preventDefault: () => void }) => {
    e.preventDefault()
    if (!asking) return
    if (!cred.verify(pw)) return setPwError('Senha incorreta. Se não lembrar a senha, desconecte e adicione a chave novamente.')
    setUnlocked(true)
    setShown((v) => ({ ...v, [asking]: true }))
    setAsking(null)
  }

  const [usage, setUsage] = useState<Usage | null>(null)
  const [error, setError] = useState<string | null>(null)

  const load = useCallback(async () => {
    if (!apiKey) return
    setError(null)
    api.usage().then(setUsage, (e) => setError(friendlyError(e)))
  }, [api, apiKey])

  useEffect(() => {
    load()
  }, [load])

  return (
    <div className="settings-page">
      <PageHead title="Configurações" />

      <Card>
        <CardHead icon="palette-line" title="Aparência" />
        <div className="setting">
          <div>
            <h3>Tema</h3>
          </div>
          <Segmented label="Tema" value={prefs.mode} onChange={prefs.setMode} options={THEME_OPTIONS} />
        </div>
        <div className="setting">
          <div>
            <h3>Tamanho do texto</h3>
          </div>
          <Segmented label="Tamanho do texto" value={prefs.textSize} onChange={prefs.setTextSize} options={TEXT_OPTIONS} />
        </div>
      </Card>

      <div className="col">
        <Card>
          <CardHead icon="shield-keyhole-line" title="Conexão">
            <Button size="sm" variant="danger-ghost" icon="logout-box-r-line" onClick={onDisconnect}>Desconectar</Button>
          </CardHead>
          <div className="secret-list">
            <SecretRow icon="server-line" label="Servidor" value={cred.server || defaultServer} shown={shown.server} onToggle={() => toggle('server')} onEdit={() => setChanging('server')} />
            <SecretRow icon="key-2-line" label="Chave de acesso" value={apiKey} shown={shown.key} onToggle={() => toggle('key')} onEdit={() => setChanging('key')} />
          </div>
        </Card>

        <Card>
          <CardHead icon="pie-chart-2-line" title="Uso da conta" />
          {error ? (
            <div className="card-pad"><Alert>{error}</Alert></div>
          ) : usage ? (
            <div className="meters">
              <Meter label="Documentos" value={usage.documents} max={usage.quotas.documents} />
              <Meter label="Espaço usado" value={usage.bytes} max={usage.quotas.bytes} fmt={formatBytes} />
              <Meter label="Solicitações hoje" value={usage.requests_today} max={usage.quotas.requests_per_day} />
            </div>
          ) : (
            <div className="card-pad muted">Carregando…</div>
          )}
        </Card>
      </div>

      <Card>
        <div className="setting">
          <div>
            <h3>Limpar dados deste navegador</h3>
            <p>Apaga a chave salva, as listas de documentos e o histórico de conversas guardados aqui. Nada é apagado no servidor.</p>
          </div>
          <Button
            variant="danger-ghost"
            icon="eraser-line"
            onClick={() => {
              if (!window.confirm('Apagar todos os dados salvos neste navegador? Você precisará informar a chave de acesso de novo.')) return
              Object.keys(localStorage).filter((k) => k.startsWith('vrag.') && k !== 'vrag.theme' && k !== 'vrag.textSize').forEach((k) => localStorage.removeItem(k))
              window.location.reload()
            }}
          >
            Limpar dados
          </Button>
        </div>
      </Card>

      {asking && (
        <Modal title="Confirme sua senha" icon="lock-password-line" onClose={() => setAsking(null)}>
          <form className="col" onSubmit={unlock}>
            <Field label="Senha de proteção" htmlFor="unlock-pw">
              <input id="unlock-pw" className="input" type="password" value={pw} onChange={(e) => setPw(e.target.value)} autoComplete="current-password" autoFocus required />
            </Field>
            {pwError && <Alert>{pwError}</Alert>}
            <div className="row" style={{ justifyContent: 'flex-end' }}>
              <Button variant="ghost" onClick={() => setAsking(null)}>Cancelar</Button>
              <Button variant="primary" type="submit" icon="eye-line">Exibir</Button>
            </div>
          </form>
        </Modal>
      )}

      {changing && (
        <Modal title={changing === 'key' ? 'Editar chave de acesso' : 'Editar servidor'} icon={changing === 'key' ? 'key-2-line' : 'server-line'} onClose={() => setChanging(null)}>
          <ConnectionForm
            cred={cred}
            mode={changing === 'key' ? 'change' : 'server'}
            onDone={() => {
              setChanging(null)
              setShown({ server: false, key: false })
              toast('success', changing === 'key' ? 'Chave de acesso atualizada.' : 'Servidor atualizado.')
            }}
          />
        </Modal>
      )}
    </div>
  )
}
