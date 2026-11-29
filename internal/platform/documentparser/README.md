# Isolated document extraction

Build the helper as a static Linux executable:

```sh
CGO_ENABLED=0 go build -o hr-document-parser ./internal/platform/documentparser/cmd/hr-document-parser
```

Package it at `/usr/local/bin/hr-document-parser` (or set `HR_DOCUMENT_PARSER_BIN` to its trusted absolute path). The Linux runtime needs `bubblewrap` (`/usr/bin/bwrap`), `prlimit` (`/usr/bin/prlimit`, from util-linux), and for PDFs, Poppler's `/usr/bin/pdftotext` and its runtime libraries and fonts. The deployment must permit the namespaces used by bubblewrap; use a non-root service user and verify the deployment sandbox. The parser has no unsandboxed fallback. It excludes the gateway environment, network, and application filesystem from the worker; only the helper and PDF runtime files are mounted read-only. Non-Linux gateways or deployments without the required tools continue to serve text documents, but binary finalization reports that the isolated parser is unavailable.

The helper uses stdin for the original bytes and stdout for extraction results. The gateway bounds concurrent workers, wall time, worker CPU and address space, input, and output. Office archives also have entry, expansion, and XML depth limits. The worker extracts DOCX body text and visible XLSX sheet names and cached cell values; it does not open attachments, fetch links, evaluate formulas, or render documents. PDF extraction preserves page numbers and does not run OCR. An encrypted, damaged, over-limit, or empty document is not published.

After packaging, run `HR_TEST_PARSER_SANDBOX=1 go test ./internal/platform/documentparser -run TestPackagedSandbox` in a Linux environment with the same namespace policy as the gateway. The direct Poppler fixture test runs when `pdftotext` is on `PATH` or `HR_TEST_PDFTOTEXT` points to it.
