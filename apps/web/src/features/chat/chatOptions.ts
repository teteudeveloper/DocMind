// Opções fixas da tela de conversa.

/** Inícios de pergunta: preenchem o campo para o usuário completar. */
export const STARTERS = [
  { icon: 'question-answer-line', title: 'Tirar uma dúvida', text: 'O que o documento diz sobre ' },
  { icon: 'list-check-3', title: 'Listar pontos', text: 'Liste os principais pontos sobre ' },
  { icon: 'calendar-check-line', title: 'Prazos e valores', text: 'Qual é o prazo de ' },
]

/** Quantos trechos o servidor lê para responder (top_k). */
export const DEPTHS = [
  { value: '', label: 'Automática', hint: 'Recomendada — o servidor escolhe quanto ler' },
  { value: '3', label: 'Direta', hint: 'Respostas curtas, como um prazo ou um valor' },
  { value: '8', label: 'Equilibrada', hint: 'Boa para a maioria das perguntas' },
  { value: '16', label: 'Detalhada', hint: 'Resumos, listas e comparações — mais lenta' },
]

export const LANGUAGES = [
  { value: '', label: 'Automático', hint: 'Responde no idioma em que você perguntar' },
  { value: 'pt-BR', label: 'Português', hint: 'Sempre em português, mesmo com textos em inglês' },
  { value: 'en', label: 'Inglês', hint: 'Always in English' },
]
