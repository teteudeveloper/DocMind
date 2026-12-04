import { ApiError } from '../api/client'

/** Mensagem de erro em linguagem simples. */
export function friendlyError(e: unknown): string {
  if (e instanceof ApiError) {
    switch (e.status) {
      case 401: return 'A chave de acesso é inválida ou expirou. Confira se foi copiada por completo.'
      case 403: return 'Sua chave de acesso não tem permissão para esta ação.'
      case 404: return 'Não encontrado. O item pode ter sido excluído.'
      case 409: return 'Já existe um item com esse nome. Escolha outro.'
      case 413: return 'O arquivo é grande demais (limite de 50 MB).'
      case 422: return `Algum dado não foi aceito: ${e.message}`
      case 429: return 'Muitas solicitações seguidas. Aguarde um instante e tente de novo.'
    }
    if (e.status >= 500) return 'O servidor não respondeu como esperado. Tente novamente em instantes.'
    return e.message
  }
  if (e instanceof TypeError) return 'Não foi possível falar com o servidor. Verifique a conexão e tente novamente.'
  return (e as Error)?.message || 'Algo deu errado.'
}
