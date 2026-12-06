package usecase

import "docmind/server/internal/domain"

// Object storage layout (the adapter adds the "{tenant_id}/" prefix):
//
//	kb/{kb_id}/docs/{document_id}/{content_hash}/original
//	kb/{kb_id}/docs/{document_id}/{content_hash}/text.md

// DocumentPrefix is the folder of every object of a document.
func DocumentPrefix(kbID, documentID domain.ID) string {
	return "kb/" + kbID.String() + "/docs/" + documentID.String() + "/"
}

// OriginalKey is the key of the uploaded file.
func OriginalKey(kbID, documentID domain.ID, contentHash string) string {
	return DocumentPrefix(kbID, documentID) + contentHash + "/original"
}

// TextKey is the key of the normalized text extracted from the file.
func TextKey(kbID, documentID domain.ID, contentHash string) string {
	return DocumentPrefix(kbID, documentID) + contentHash + "/text.md"
}

// KnowledgeBasePrefix is the folder of every object of a knowledge base.
func KnowledgeBasePrefix(kbID domain.ID) string {
	return "kb/" + kbID.String() + "/"
}
