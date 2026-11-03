# 实施与验收任务

由 scripts/openspec-tasks.py 维护状态。

- [x] 1.1 实现可选 GuideReader 与来源一致性测试 | evidence: temp/integration-test-runs/20261103T033620Z-guides-2b2c8499/summary.json
- [x] 1.2 完成普通测试、vet、构建与规格校验 | evidence: CGO_ENABLED=0 go test ./...; go vet ./...; go build ./...; openspec validate template-guides-user-experience-v1 passed
