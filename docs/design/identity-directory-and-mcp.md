# UE Identity Directory and Provider MCP

Status: Accepted  
Version: v0.1  
Date: 2026-09-28  
Tracking: #4

## 1. Purpose

本设计为 ConnectionAgent first-slice 提供 reference UE identity fact owner：

```text
stable user/logical identity
  subjectRef + name + aliases

current execution identity
  IMSI

per-Trial provenance fence
  mappingRevision
```

核心要求：

> 名字/逻辑 subject 可以稳定，IMSI 可以在 Environment/Trial 之间动态变化。任何 Skill、Benchmark、Agent 或静态 fixture 都不能把旧 IMSI 当成长期 authority。

## 2. Owner

`ca-5gc-sim/internal/identity` 拥有 reference identity directory。

它不是：

```text
Benchmark GroundTruth injection
Agent memory
Skill-local roster
Runtime-owned identity database
registration ue.identity.resolve replacement
```

它是 reference Environment 的 provider-side fact owner。

## 3. Directory contract

Entry：

```text
subjectRef
name
aliases[]
imsi
```

Directory：

```text
mappingRevision
entries[]
```

lookup 输入：

```text
reference = user-visible name or alias
```

lookup semantic result：

```text
RESOLVED
NOT_FOUND
AMBIGUOUS
```

`RESOLVED` 返回：

```text
subjectRef
canonicalName
matchedBy = NAME | ALIAS
imsi
mappingRevision
```

`NOT_FOUND` 仍返回当前 `mappingRevision`，证明“不存在”是在哪个 mapping snapshot 上判断的。

`AMBIGUOUS` 返回候选 subjectRef/name，但**不返回被擅自选择的 IMSI**。

## 4. Dynamic remap

允许：

```text
Trial A:
  Alice -> ue-a -> 001010000000001
  mappingRevision = rev-1

Trial B:
  Alice -> ue-a -> 001010000000099
  mappingRevision = rev-2
```

要求：

```text
logical subject unchanged
name unchanged
IMSI changed
revision changed
old IMSI no longer authoritative
```

configuration 是 complete atomic replacement，不做隐式 partial merge。

可选 `expectedRevision` 是 control-plane compare-and-swap fence；不匹配时 fail closed。

## 5. MCP surfaces

同一 directory 暴露两个**物理分离**的 MCP server：

```text
/provider/mcp/identity
  MCP server: ca-5gc-sim-identity-provider
  Tool:
    lookup_ue_identity
  effect:
    read_only

/internal/mcp/identity-control
  MCP server: ca-5gc-sim-identity-control
  Tool:
    configure_ue_identity
  effect:
    mutation / trusted control
```

两者共享同一个 owner-local directory，但 Tool Catalog 不共享。

因此：

```text
provider list_tools
  contains lookup only

control list_tools
  contains configure only
```

## 6. Agent / Runtime boundary

Agent-visible path：

```text
Agent
  -> ca-mcp
  -> RuntimeHost admitted ue.identity.lookup
  -> ProviderBinding
  -> /provider/mcp/identity
  -> lookup_ue_identity
```

`ca-mcp` 仍然不保存 name↔IMSI mapping。

trusted Environment/Test path：

```text
Benchmark Engine / Lab / trusted setup
  -> /internal/mcp/identity-control
  -> configure_ue_identity
```

control MCP server **不得**被注册成 Agent Tool，也不得进入 Runtime Resolved CA Toolset。

## 7. Trial isolation

World reset 后：

```text
identity mapping
  -> cleared

mappingRevision
  -> identity-<newWorldGeneration>-empty
```

随后 trusted Environment control 必须为本 Trial 配置新的 mapping。

这样可以防止：

```text
Trial N old IMSI
  -> leaked into Trial N+1
```

## 8. Benchmark alignment

Benchmark source：

```text
TrialSubjectBinding
  = subjectRef + user-visible name/alias

identityBinding
  = subjectRef + current IMSI + mappingRevision
```

reference Environment 将这两份 binding 投影成 `configure_ue_identity` 输入。

这只是 Environment realization/configuration，不是把 private truth直接送给 Agent。

LLM-bearing path仍必须通过 read-only lookup 得到当前 IMSI。

RUNTIME_ONLY 可以直接使用同一 Trial identityBinding 已解析后的 IMSI。

## 9. Error and ambiguity rules

禁止：

```text
NOT_FOUND -> guess IMSI
AMBIGUOUS -> choose first candidate
revision mismatch -> overwrite anyway
same mappingRevision -> silently change mapping
reuse prior Trial lookup after revision changed
```

## 10. Implementation

Production：

```text
internal/identity/directory.go
internal/identitymcp/server.go
internal/httpapi/server.go
internal/app/app.go
```

Focused tests：

```text
internal/identity/directory_test.go
internal/identitymcp/server_test.go
```

关键回归：

```text
resolved / alias / not-found / ambiguous
revision fence
same Alice remapped to new IMSI
provider/control Tool Catalog physical separation
control MCP update observed by provider MCP
world reset clears identity mapping
```

## 11. Compatibility

该 identity MCP 是独立 Provider contract/surface，不修改现有 C2/C6 含义。

因此：

```text
C2/C6 wire semantic
  unchanged

new provider MCP route
  additive owner surface

Agent-facing MCP
  unchanged

legacy ue.identity.resolve registration semantic
  unchanged
```

Runtime Registry 中的 `ue.identity.lookup@v1` 与旧 `ue.identity.resolve@v1` 必须保持不同 capability identity。

## 12. Current acceptance boundary

本仓可验证：

```text
owner-local directory semantics
dynamic remap
MCP Tool surface separation
MCP control->lookup propagation
reset clearing
go test / go vet
```

跨仓 live acceptance仍另行验证：

```text
ca-mcp
  -> RuntimeHost
  -> Provider MCP adapter
  -> ca-5gc-sim identity provider
```

在该链路真实执行前，不宣称 cross-repo live PASS。
