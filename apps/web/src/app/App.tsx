import { useEffect, useMemo, useState } from 'react'
import { createApi } from '../shared/api/client'
import { useStored } from '../shared/hooks/useStored'
import { usePreferences } from '../shared/hooks/useTheme'
import { useKnowledgeBases } from '../features/knowledge-bases/useKnowledgeBases'
import Sidebar, { SECTIONS, type Section } from './layout/Sidebar'
import Topbar from './layout/Topbar'
import CreateKnowledgeBaseModal, { CreateFolderForm } from '../features/knowledge-bases/CreateKnowledgeBaseModal'
import { DeleteFolderModal, RenameFolderModal } from '../features/knowledge-bases/FolderModals'
import { forgetFolder } from '../shared/lib/localStore'
import { Button, Card, EmptyState } from '../shared/ui'
import { useToast } from '../shared/ui/Toast'
import WelcomePage from '../features/auth/WelcomePage'
import ChatPage from '../features/chat/ChatPage'
import DocumentsPage from '../features/documents/DocumentsPage'
import SearchPage from '../features/search/SearchPage'
import SettingsPage from '../features/settings/SettingsPage'
import type { KnowledgeBase } from '../shared/api/types'
import { useCredentials } from '../features/auth/credentials'

export default function App() {
  const prefs = usePreferences()
  const toast = useToast()
  const cred = useCredentials()
  const apiKey = cred.apiKey
  const [kbSlug, setKbSlug] = useStored<string | null>('docmind.kb', null)
  const [section, setSection] = useStored<Section>('docmind.section', 'chat')
  const [creating, setCreating] = useState(false)
  const [folderAction, setFolderAction] = useState<'rename' | 'delete' | null>(null)
  const [navOpen, setNavOpen] = useState(false)
  const [collapsed, setCollapsed] = useStored('docmind.sidebarCollapsed', false)

  const api = useMemo(() => createApi({ apiKey }), [apiKey])
  const { kbs, loaded, error, reload } = useKnowledgeBases(api, !!apiKey)
  const kb = kbs.find((k) => k.slug === kbSlug) ?? null

  // Mantém uma pasta válida selecionada.
  useEffect(() => {
    if (loaded && !kb && kbs.length) setKbSlug(kbs[0].slug)
  }, [loaded, kb, kbs, setKbSlug])


  if (cred.status !== 'unlocked') return <WelcomePage cred={cred} onDone={() => toast('success', 'Conectado ao servidor.')} />

  const go = (s: Section) => {
    setSection(s)
    setNavOpen(false)
  }
  const onCreated = async (created: KnowledgeBase) => {
    setCreating(false)
    await reload()
    setKbSlug(created.slug)
    setSection('docs')
    toast('success', `Pasta “${created.name}” criada. Agora envie seus documentos.`)
  }
  const onRenamed = async (renamed: KnowledgeBase) => {
    setFolderAction(null)
    await reload()
    toast('success', `Pasta renomeada para “${renamed.name}”.`)
  }
  const onDeleted = async (deleted: KnowledgeBase) => {
    setFolderAction(null)
    forgetFolder(deleted.slug)
    setKbSlug(kbs.find((k) => k.slug !== deleted.slug)?.slug ?? null)
    await reload()
    toast('success', `Pasta “${deleted.name}” excluída.`)
  }

  const current = SECTIONS.find((s) => s.id === section) ?? SECTIONS[0]
  const status = error ? 'err' : 'ok'

  let content
  if (section === 'settings') {
    content = (
      <SettingsPage
        api={api}
        kb={kb}
        prefs={prefs}
        cred={cred}
        onDisconnect={() => {
          cred.clear()
          toast('info', 'Você foi desconectado.')
        }}
      />
    )
  } else if (error) {
    content = (
      <Card>
        <EmptyState
          icon="wifi-off-line"
          title="Não foi possível acessar o servidor"
          actions={<><Button variant="primary" icon="refresh-line" onClick={reload}>Tentar de novo</Button><Button icon="settings-3-line" onClick={() => go('settings')}>Revisar conexão</Button></>}
        >
          {error}
        </EmptyState>
      </Card>
    )
  } else if (!loaded) {
    content = <div className="muted" role="status">Carregando…</div>
  } else if (!kb) {
    content = (
      <Card className="welcome-card" >
        <div className="welcome-hero">
          <div className="brand-mark"><i className="ri-folder-add-line" aria-hidden="true" /></div>
          <h1>Crie sua primeira pasta</h1>
          <p>Pastas organizam seus documentos por assunto. Você pode criar quantas quiser.</p>
        </div>
        <div className="card-pad" style={{ borderTop: '1px solid var(--border)' }}>
          <CreateFolderForm api={api} onCreated={onCreated} />
        </div>
      </Card>
    )
  } else if (section === 'chat') {
    content = <ChatPage key={kb.slug} api={api} kb={kb} onGoDocs={() => go('docs')} />
  } else if (section === 'docs') {
    content = <DocumentsPage key={kb.slug} api={api} kb={kb} />
  } else {
    content = <SearchPage key={kb.slug} api={api} kb={kb} />
  }

  const fill = (section === 'chat' || section === 'search') && kb && !error
  return (
    <div className={['shell', navOpen && 'nav-open', collapsed && 'collapsed'].filter(Boolean).join(' ')}>
      <Sidebar
        kbs={kbs}
        kb={kb}
        section={section}
        status={status}
        collapsed={collapsed}
        onToggleCollapse={() => setCollapsed((v) => !v)}
        onSelectKb={(s) => {
          setKbSlug(s)
          setNavOpen(false)
        }}
        onSection={go}
        onCreateKb={() => setCreating(true)}
        onRenameKb={() => setFolderAction('rename')}
        onDeleteKb={() => setFolderAction('delete')}
      />
      <div className="scrim" onClick={() => setNavOpen(false)} />
      <div className="main">
        <Topbar title={current.label} folder={section !== 'settings' ? kb?.name : undefined} prefs={prefs} onMenu={() => setNavOpen(true)} />
        <main className={['page', fill && 'fill', !kb && section !== 'settings' && 'narrow'].filter(Boolean).join(' ')} id="conteudo">
          {content}
        </main>
      </div>
      {creating && <CreateKnowledgeBaseModal api={api} onClose={() => setCreating(false)} onCreated={onCreated} />}
      {kb && folderAction === 'rename' && <RenameFolderModal api={api} kb={kb} onClose={() => setFolderAction(null)} onRenamed={onRenamed} />}
      {kb && folderAction === 'delete' && <DeleteFolderModal api={api} kb={kb} onClose={() => setFolderAction(null)} onDeleted={() => onDeleted(kb)} />}
    </div>
  )
}
