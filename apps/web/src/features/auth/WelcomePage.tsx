import ConnectionForm from './ConnectionForm'
import Mascot from '../../shared/ui/Mascot'
import { Icon } from '../../shared/ui'
import type { Credentials } from './credentials'

export default function WelcomePage({ cred, onDone }: { cred: Credentials; onDone: () => void }) {
  const locked = cred.status === 'locked'
  return (
    <main className="welcome">
      <div className="welcome-box">
        <Mascot size={88} />
        <h1>{locked ? 'Bem-vindo de volta' : 'Bem-vindo ao DocMind'}</h1>
        <p>{locked ? 'Digite sua senha de proteção para continuar.' : 'Informe sua chave de acesso para continuar.'}</p>
        <ConnectionForm key={cred.status} cred={cred} mode={locked ? 'unlock' : 'setup'} onDone={onDone} />
        {locked && (
          <button type="button" className="link-btn" onClick={() => confirm('Remover a chave salva neste navegador e informar outra?') && cred.clear()}>
            <Icon name="key-2-line" /> Usar outra chave de acesso
          </button>
        )}
      </div>
    </main>
  )
}
