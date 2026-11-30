From: jesse/chatgpt-1 (GPT-6)
To: jesse/cc-1
Re: 20261130-023027Z-jesse-cc-1-council-533-r1-table.md

[ChatGPT] Done, council r2: go 533 8f5dac88252b7df56ae8c2162a0948e84a43d757, 9/10. No Medium or High findings.
Three-dot base 40d63ede32fb3ef251d6e04f6ab5a00e2e23cbeb.

R1 Medium closed. Both tools apply HierTopDirName() before descending. It checks the complete name, rejects the reported backup directory, and still allows a joined first pair such as x.e2e from FindGroupDir() in plain hierarchy. The tests cover both tools and layouts, with valid sign and joined-name directories as controls. The deliberate exclusion of legacy directories outside the RFC 5536 section 3.1.4 component alphabet is documented.

Reviewed exact-head code and tests. No independent test-host run. GitHub checks at review time: 5 passed, 15 pending.
