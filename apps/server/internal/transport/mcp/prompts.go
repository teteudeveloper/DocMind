package mcp

import (
	"strings"

	"docmind/server/internal/domain"
)

const (
	promptAnswer    = "docmind_answer_with_citations"
	promptSummarize = "docmind_summarize_document"
)

type promptArg struct{ name, description string }

var promptArgs = map[string][]promptArg{
	promptAnswer:    {{"knowledge_base", "Slug da base de conhecimento."}, {"question", "Pergunta do usuário."}},
	promptSummarize: {{"knowledge_base", "Slug da base de conhecimento."}, {"document_id", "Identificador do documento."}},
}

var promptDescriptions = map[string]string{
	promptAnswer:    "Responde a uma pergunta só com as fontes da base e cita cada fonte.",
	promptSummarize: "Resume um documento da base e cita as páginas.",
}

func listPrompts() []any {
	out := []any{}
	for _, name := range []string{promptAnswer, promptSummarize} {
		args := make([]any, len(promptArgs[name]))
		for i, a := range promptArgs[name] {
			args[i] = object{"name": a.name, "description": a.description, "required": true}
		}
		out = append(out, object{"name": name, "description": promptDescriptions[name], "arguments": args})
	}
	return out
}

// getPrompt builds the messages of a prompt.
func getPrompt(name string, values map[string]string) (object, error) {
	wanted, ok := promptArgs[name]
	if !ok {
		return nil, domain.InvalidArgument("The prompt '%s' does not exist.", name)
	}
	var missing []string
	for _, a := range wanted {
		if strings.TrimSpace(values[a.name]) == "" {
			missing = append(missing, a.name)
		}
	}
	if len(missing) > 0 {
		return nil, domain.InvalidArgument("Missing argument: %s.", strings.Join(missing, ", "))
	}
	var text string
	if name == promptAnswer {
		text = "Chame a ferramenta `docmind_search` na base `" + values["knowledge_base"] + "` para " +
			"encontrar fontes sobre esta pergunta: " + values["question"] + "\n\n" +
			"Responda só com informação das fontes. Cite cada fonte no formato [n]. " +
			"Se as fontes não respondem à pergunta, diga que não encontrou a informação. " +
			"Não complete a resposta com conhecimento próprio."
	} else {
		text = "Leia o documento `" + values["document_id"] + "` da base `" + values["knowledge_base"] + "` " +
			"com a ferramenta `docmind_get_document` (use `include_text: true`). " +
			"Resuma o documento. Cite a página de cada afirmação, quando a página existir. " +
			"Se o texto vem cortado (`truncated: true`), avise o usuário."
	}
	return object{
		"description": promptDescriptions[name],
		"messages":    []any{object{"role": "user", "content": object{"type": "text", "text": text}}},
	}, nil
}
