package mcp

import (
	"docmind/server/internal/domain"
)

func uuidSchema() object { return object{"type": "string", "format": "uuid"} }

// Nullable fields use anyOf, not a list in "type": some clients accept one "type" only.
func nullable(t object) object { return object{"anyOf": []any{t, object{"type": "null"}}} }

func nullableString() object { return nullable(object{"type": "string"}) }
func nullableInt() object    { return nullable(object{"type": "integer"}) }
func nullableTime() object   { return nullable(object{"type": "string", "format": "date-time"}) }
func nullableObject() object {
	return nullable(object{"type": "object", "additionalProperties": true})
}

// readTools returns the read tools in the order of the contract.
func readTools() []toolSpec {
	return []toolSpec{
		{
			name: "docmind_list_knowledge_bases",
			description: "Lista as bases de conhecimento que a sua chave pode ler. Use esta ferramenta " +
				"antes de `docmind_search` ou `docmind_query` se você não sabe o `slug` da base.",
			input: object{"type": "object", "properties": object{}, "additionalProperties": false},
			output: object{"type": "object", "required": []string{"knowledge_bases"}, "properties": object{
				"knowledge_bases": object{"type": "array", "items": object{
					"type":     "object",
					"required": []string{"slug", "name", "language", "document_count", "updated_at"},
					"properties": object{
						"slug": object{"type": "string"}, "name": object{"type": "string"}, "language": object{"type": "string"},
						"document_count": object{"type": "integer"}, "updated_at": object{"type": "string", "format": "date-time"},
					},
				}},
			}},
			role: domain.RoleReader, group: GroupLight, idempotent: true, handler: listKnowledgeBases,
		},
		{
			name: "docmind_search",
			description: "Busca trechos de documentos em uma base de conhecimento. Devolve os trechos com " +
				"pontuação e a origem de cada trecho. Use esta ferramenta quando você quer ler as " +
				"fontes e escrever a resposta você mesmo. Para receber uma resposta pronta com " +
				"citações, use `docmind_query`.",
			input: object{
				"type": "object", "required": []string{"knowledge_base", "query"}, "additionalProperties": false,
				"properties": object{
					"knowledge_base": object{"type": "string", "description": "Slug da base."},
					"query":          object{"type": "string", "minLength": 1, "maxLength": 4000},
					"top_k":          object{"type": "integer", "minimum": 1, "maximum": 50, "default": 8},
					"filters": object{
						"type": "object",
						"description": `Filtro por metadados do documento. Formato: {"campo": valor} para igualdade, ` +
							`ou {"campo": {"in": [valores]}}.`,
						"additionalProperties": true,
					},
					"rerank": object{"type": "boolean", "description": "Sem valor: usa a configuração da base."},
				},
			},
			output: object{"type": "object", "required": []string{"results", "trace_id"}, "properties": object{
				"results": object{"type": "array", "items": object{
					"type":     "object",
					"required": []string{"rank", "score", "chunk_id", "document_id", "document_title", "text"},
					"properties": object{
						"rank": object{"type": "integer"}, "score": object{"type": "number"},
						"chunk_id": uuidSchema(), "document_id": uuidSchema(),
						"document_title": object{"type": "string"}, "text": object{"type": "string"},
						"page": nullableInt(), "section": nullableString(),
						"resource_uri": object{"type": "string", "description": "URI do resource do documento."},
					},
				}},
				"trace_id": nullableString(),
			}},
			role: domain.RoleReader, group: GroupSearch, idempotent: true, handler: search,
		},
		{
			name: "docmind_query",
			description: "Faz uma pergunta a uma base de conhecimento e devolve uma resposta gerada só a " +
				"partir das fontes, com citações no formato [n]. Se `grounded` é false, as fontes " +
				"não têm a resposta. Nesse caso, não complete a resposta com conhecimento próprio " +
				"sem avisar o usuário.",
			input: object{
				"type": "object", "required": []string{"knowledge_base", "question"}, "additionalProperties": false,
				"properties": object{
					"knowledge_base": object{"type": "string"},
					"question":       object{"type": "string", "minLength": 1, "maxLength": 4000},
					"top_k":          object{"type": "integer", "minimum": 1, "maximum": 50},
					"filters":        object{"type": "object", "additionalProperties": true},
					"language":       object{"type": "string", "enum": []string{"pt-BR", "en"}},
				},
			},
			output: object{"type": "object", "required": []string{"answer", "grounded", "citations", "trace_id"}, "properties": object{
				"answer": object{"type": "string"}, "grounded": object{"type": "boolean"},
				"citations": object{"type": "array", "items": object{
					"type":     "object",
					"required": []string{"index", "document_id", "chunk_id", "document_title"},
					"properties": object{
						"index": object{"type": "integer"}, "document_id": uuidSchema(), "chunk_id": uuidSchema(),
						"document_title": object{"type": "string"}, "page": nullableInt(), "resource_uri": object{"type": "string"},
					},
				}},
				"model": object{"type": "string"}, "prompt_version": object{"type": "string"},
				"usage": object{"type": "object", "properties": object{
					"input_tokens": object{"type": "integer"}, "output_tokens": object{"type": "integer"},
				}},
				"trace_id": nullableString(),
			}},
			role: domain.RoleReader, group: GroupGeneration, idempotent: false, handler: query,
		},
		{
			name: "docmind_get_document",
			description: "Lê os metadados de um documento e, se você pedir, o texto do documento. O texto " +
				"pode vir cortado. Nesse caso, `truncated` é true.",
			input: object{
				"type": "object", "required": []string{"knowledge_base", "document_id"}, "additionalProperties": false,
				"properties": object{
					"knowledge_base": object{"type": "string"},
					"document_id":    uuidSchema(),
					"include_text":   object{"type": "boolean", "default": false},
					"max_chars":      object{"type": "integer", "minimum": 1000, "maximum": 100000, "default": 20000},
				},
			},
			output: object{"type": "object", "required": []string{"document"}, "properties": object{
				"document": object{
					"type":     "object",
					"required": []string{"id", "title", "source_type", "mime_type", "metadata"},
					"properties": object{
						"id": uuidSchema(), "title": object{"type": "string"}, "source_type": object{"type": "string"},
						"source_uri": nullableString(), "mime_type": object{"type": "string"}, "version": nullableInt(),
						"metadata":   object{"type": "object", "additionalProperties": true},
						"created_at": nullableTime(), "updated_at": nullableTime(),
						"text": object{"type": "string"}, "truncated": object{"type": "boolean"},
					},
				},
			}},
			role: domain.RoleReader, group: GroupLight, idempotent: true, handler: getDocument,
		},
		{
			name: "docmind_get_ingestion_status",
			description: "Informa o estado de um job de ingestão, de reindexação ou de avaliação. Os " +
				"estados finais são succeeded, failed e cancelled.",
			input: object{"type": "object", "required": []string{"job_id"}, "additionalProperties": false, "properties": object{"job_id": uuidSchema()}},
			output: object{"type": "object", "required": []string{"job"}, "properties": object{
				"job": object{
					"type":     "object",
					"required": []string{"id", "kind", "status", "steps"},
					"properties": object{
						"id": uuidSchema(), "kind": object{"type": "string"}, "status": object{"type": "string"},
						"steps": object{"type": "array", "items": object{
							"type":     "object",
							"required": []string{"name", "status", "attempt"},
							"properties": object{
								"name": object{"type": "string"}, "status": object{"type": "string"},
								"attempt": object{"type": "integer"}, "error": nullableObject(),
							},
						}},
						"result": nullableObject(), "error": nullableObject(),
						"created_at": nullableTime(), "started_at": nullableTime(), "finished_at": nullableTime(),
					},
				},
			}},
			role: domain.RoleReader, group: GroupLight, idempotent: true, handler: getIngestionStatus,
		},
	}
}
