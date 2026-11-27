-- 合同续签记录(PRD ORG-007 要求「续签记录」)。
-- 续签时关闭旧文档并新建一条,以 renewed_from_document_id 指向被续签的前一份,
-- 便于回溯同一合同的续签链。
ALTER TABLE employment_documents
    ADD COLUMN renewed_from_document_id BIGINT UNSIGNED NULL AFTER status;
