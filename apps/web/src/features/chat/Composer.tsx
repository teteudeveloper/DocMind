import type { RefObject } from 'react'
import { Icon } from '../../shared/ui'
import ChipMenu from '../../shared/ui/ChipMenu'
import { DEPTHS, LANGUAGES } from './chatOptions'

interface Props {
  inputRef: RefObject<HTMLTextAreaElement | null>
  placeholder: string
  question: string
  onQuestionChange: (text: string) => void
  depth: string
  onDepthChange: (value: string) => void
  language: string
  onLanguageChange: (value: string) => void
  loading: boolean
  onSubmit: () => void
  onStop: () => void
}

/** Campo da pergunta com nível de detalhe, idioma e botão de enviar/parar. */
export default function Composer(p: Props) {
  return (
    <form
      className="composer"
      onSubmit={(e) => {
        e.preventDefault()
        p.onSubmit()
      }}
    >
      <div className="composer-box">
        <label htmlFor="question" className="sr-only">Sua pergunta</label>
        <textarea
          id="question"
          ref={p.inputRef}
          rows={1}
          placeholder={p.placeholder}
          value={p.question}
          autoFocus
          onChange={(e) => {
            p.onQuestionChange(e.target.value)
            e.target.style.height = 'auto'
            e.target.style.height = `${e.target.scrollHeight}px`
          }}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && !e.shiftKey) {
              e.preventDefault()
              p.onSubmit()
            }
          }}
        />
        <div className="composer-bar">
          <ChipMenu up icon="stack-line" label="Nível de detalhe" value={p.depth} onChange={p.onDepthChange} options={DEPTHS} />
          <ChipMenu up icon="translate-2" label="Idioma da resposta" value={p.language} onChange={p.onLanguageChange} options={LANGUAGES} />
          <span className="grow" />
          {p.loading ? (
            <button type="button" className="send-btn stop" onClick={p.onStop} aria-label="Parar" title="Parar">
              <Icon name="stop-fill" />
            </button>
          ) : (
            <button type="submit" className="send-btn" disabled={!p.question.trim()} aria-label="Perguntar" title="Perguntar (Enter)">
              <Icon name="arrow-up-line" />
            </button>
          )}
        </div>
      </div>
    </form>
  )
}
