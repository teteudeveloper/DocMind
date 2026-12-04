import ConnectionForm from './ConnectionForm'
import Mascot from '../../shared/ui/Mascot'
import type { Credentials } from './credentials'

export default function WelcomePage({ cred, onDone }: { cred: Credentials; onDone: () => void }) {
  const protect = cred.needsPassword
  return (
    <main className="welcome">
      <div className="welcome-box">
        <Mascot size={88} />
        <h1>{protect ? 'Proteja sua chave de acesso' : 'Bem-vindo ao DocMind'}</h1>
        <p>{protect ? 'Crie uma senha para exibir a chave e o servidor nas configurações.' : 'Informe sua chave de acesso para continuar.'}</p>
        <ConnectionForm cred={cred} mode={protect ? 'protect' : 'setup'} onDone={onDone} />
      </div>
    </main>
  )
}
