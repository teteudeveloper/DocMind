import { useState } from 'react'
import { createApi } from '../../shared/api/client'
import { friendlyError } from '../../shared/lib/errors'
import type { Credentials } from './credentials'
import { Alert, Button, Field, Icon } from '../../shared/ui'

type Mode = 'setup' | 'unlock' | 'change'

function SecretInput({ id, icon, value, onChange, placeholder, autoComplete, autoFocus }: {
  id: string; icon: string; value: string; onChange: (v: string) => void; placeholder: string; autoComplete: string; autoFocus?: boolean
}) {
  const [show, setShow] = useState(false)
  return (
    <div className="input-icon">
      <Icon name={icon} />
      <input
        id={id}
        className="input input-lg"
        type={show ? 'text' : 'password'}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        placeholder={placeholder}
        autoComplete={autoComplete}
        autoFocus={autoFocus}
        spellCheck={false}
        required
        style={{ paddingRight: '3rem' }}
      />
      <button type="button" className="icon-btn" onClick={() => setShow((v) => !v)} aria-label={show ? 'Ocultar' : 'Exibir'} title={show ? 'Ocultar' : 'Exibir'}>
        <Icon name={show ? 'eye-off-line' : 'eye-line'} />
      </button>
    </div>
  )
}

const SUBMIT: Record<Mode, string> = { setup: 'Conectar', unlock: 'Desbloquear', change: 'Salvar nova chave' }

/**
 * setup: chave + nova senha · unlock: senha para abrir a chave salva · change: nova chave + senha atual.
 * A chave é testada antes de salvar.
 */
export default function ConnectionForm({ cred, mode, onDone }: { cred: Credentials; mode: Mode; onDone?: () => void }) {
  const [key, setKey] = useState('')
  const [pw, setPw] = useState('')
  const [pw2, setPw2] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const needsKey = mode === 'setup' || mode === 'change'
  const newPassword = mode === 'setup'

  async function submit(e: { preventDefault: () => void }) {
    e.preventDefault()
    setError(null)
    if (newPassword) {
      if (pw.length < 8) return setError('A senha precisa ter pelo menos 8 caracteres.')
      if (pw !== pw2) return setError('As senhas não coincidem.')
    }
    setBusy(true)
    // A verificação da senha leva alguns décimos de segundo: deixa o indicador aparecer antes.
    await new Promise((r) => setTimeout(r, 30))
    if (mode === 'unlock') {
      if (!cred.unlock(pw)) setError('Senha incorreta.')
      else onDone?.()
      return setBusy(false)
    }
    if (!newPassword && !cred.verify(pw)) {
      setBusy(false)
      return setError('Senha incorreta.')
    }
    const k = key.trim()
    try {
      const api = createApi({ apiKey: k })
      await api.health()
      await api.listKbs()
      cred.save(k, pw)
      onDone?.()
    } catch (err) {
      setError(friendlyError(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <form className="col" onSubmit={submit}>
      {needsKey && (
        <Field label={mode === 'change' ? 'Nova chave de acesso' : 'Chave de acesso'} htmlFor="api-key">
          <SecretInput id="api-key" icon="key-2-line" value={key} onChange={setKey} placeholder="Insira a chave fornecida pelo administrador" autoComplete="off" autoFocus />
        </Field>
      )}
      <Field label="Senha de proteção" htmlFor="vault-pw">
        <SecretInput
          id="vault-pw"
          icon="lock-password-line"
          value={pw}
          onChange={setPw}
          placeholder={newPassword ? 'Crie uma senha com pelo menos 8 caracteres' : 'Digite sua senha de proteção'}
          autoComplete={newPassword ? 'new-password' : 'current-password'}
          autoFocus={mode === 'unlock'}
        />
      </Field>
      {newPassword && (
        <Field label="Confirmar senha" htmlFor="vault-pw2">
          <SecretInput id="vault-pw2" icon="lock-password-line" value={pw2} onChange={setPw2} placeholder="Repita a senha" autoComplete="new-password" />
        </Field>
      )}
      {error && <Alert>{error}</Alert>}
      <Button variant="primary" size="lg" type="submit" loading={busy} block>
        {busy ? 'Verificando…' : SUBMIT[mode]}
      </Button>
    </form>
  )
}
