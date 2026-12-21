import {useState} from "react";
import {z} from "zod";
import {api} from "@/lib/http";
import {enumLabel} from "@/lib/format";
import {useAction, useResource} from "@/lib/requests";
import {empty, probeTemplateSchema} from "@/schemas";
import {
  Button, EmptyState, ErrorLine, Field, Form, FormGrid, FormSection, Input, InsetGroup, InsetRow,
  Overlay, Resource, Select, Stack, Textarea, withSiteKey,
} from "@/ui";

const protocolLabels: Record<string, string> = {
  chat_completions: "对话补全",
  responses: "响应接口",
  messages: "消息接口",
};

const matchKindLabels: Record<string, string> = {
  exact_number: "精确数值",
  contains: "包含匹配",
  regex: "正则匹配",
  status_ok: "流式可用",
};

function protocolLabel(value: string) {
  return protocolLabels[value] ?? enumLabel(value, value);
}

function matchKindLabel(value: string) {
  return matchKindLabels[value] ?? enumLabel(value, value);
}

export function ProbeTemplatesDialog({open, siteKey = "", onClose}: {open: boolean; siteKey?: string; onClose: () => void}) {
  const [rev, bump] = useState(0);
  const tplPath = withSiteKey("/admin/patrol/templates", siteKey);
  const list = useResource(() => api(tplPath, z.array(probeTemplateSchema)), tplPath, open, rev);
  const [name, setName] = useState("");
  const [protocol, setProtocol] = useState("chat_completions");
  const [sysPrompt, setSysPrompt] = useState("");
  const [userPrompt, setUserPrompt] = useState("");
  const [effort, setEffort] = useState("");
  const [matchKind, setMatchKind] = useState("exact_number");
  const [expected, setExpected] = useState("");
  const act = useAction();

  return (
    <Overlay
      open={open}
      onClose={onClose}
      title="自定义探针模板管理"
      busy={act.busy}
      footer={
        <>
          <Button variant="outline" onClick={onClose}>关闭</Button>
          <Button type="submit" form="new-probe-tpl" busy={act.busy}>添加模板</Button>
        </>
      }
    >
      <Stack>
        <Resource state={list}>
          {items =>
            items.length === 0 ? (
              <EmptyState title="暂无自定义模板" description="可在下方录入私有糖果题、金丝雀指令或正则校验规则。" />
            ) : (
              <InsetGroup title="已有模板">
                {items.map(item => (
                  <InsetRow key={item.id} label={item.name} hint={`${protocolLabel(item.protocol)} · ${matchKindLabel(item.match_kind)}${item.expected ? `：${item.expected}` : ""}`}>
                    <Button
                      size="xs"
                      variant="destructive"
                      busy={act.busy}
                      onClick={() => void act.run(async () => {
                        await api(withSiteKey(`/admin/patrol/templates/${item.id}`, siteKey), empty, "DELETE");
                        bump(v => v + 1);
                      })}
                    >
                      删除
                    </Button>
                  </InsetRow>
                ))}
              </InsetGroup>
            )
          }
        </Resource>

        <Form
          id="new-probe-tpl"
          busy={act.busy}
          onSubmit={e => {
            e.preventDefault();
            void act.run(async () => {
              const cleanName = name.trim();
              const cleanPrompt = userPrompt.trim();
              const cleanExpected = expected.trim();
              if (!cleanName) throw new Error("请输入模板名称");
              if (!cleanPrompt) throw new Error("请输入测试题目或用户提示词");
              if (matchKind === "regex" && cleanExpected) {
                try {
                  new RegExp(cleanExpected);
                } catch {
                  throw new Error("期望匹配值为无效的正则表达式");
                }
              }
              await api(withSiteKey("/admin/patrol/templates", siteKey), probeTemplateSchema, "POST", {
                id: 0,
                name: cleanName,
                protocol,
                system_prompt: sysPrompt,
                user_prompt: cleanPrompt,
                effort,
                stream: true,
                max_tokens: 2048,
                match_kind: matchKind,
                expected: cleanExpected,
                min_reasoning_tokens: 0,
                max_ttft_ms: 0,
              });
              setName("");
              setSysPrompt("");
              setUserPrompt("");
              setExpected("");
              setEffort("");
              bump(v => v + 1);
            });
          }}
        >
          <FormSection title="新建自定义探针模板">
            <FormGrid>
              <Field label="模板名称"><Input value={name} onChange={e => setName(e.target.value)} placeholder="如：多步逻辑推理题 v2" required /></Field>
              <Field label="协议">
                <Select value={protocol} onChange={e => setProtocol(e.target.value)}>
                  <option value="chat_completions">对话补全</option>
                  <option value="responses">响应接口</option>
                  <option value="messages">消息接口</option>
                </Select>
              </Field>
            </FormGrid>
            <Field label="系统提示词（可选）"><Input value={sysPrompt} onChange={e => setSysPrompt(e.target.value)} placeholder="仅输出最终结果数字，不要解释" /></Field>
            <Field label="测试题目 / 用户提示词"><Textarea value={userPrompt} onChange={e => setUserPrompt(e.target.value)} required /></Field>
            <FormGrid>
              <Field label="判定方式">
                <Select value={matchKind} onChange={e => setMatchKind(e.target.value)}>
                  <option value="exact_number">精确数值匹配</option>
                  <option value="contains">包含指定文本</option>
                  <option value="regex">正则表达式匹配</option>
                  <option value="status_ok">仅校验流式正常返回</option>
                </Select>
              </Field>
              <Field label="期望命中值"><Input value={expected} onChange={e => setExpected(e.target.value)} placeholder="例如：21" /></Field>
            </FormGrid>
            <Field label="默认推理强度">
              <Select value={effort} onChange={e => setEffort(e.target.value)}>
                <option value="">不指定</option>
                <option value="low">低</option>
                <option value="medium">中</option>
                <option value="high">高</option>
              </Select>
            </Field>
            <ErrorLine value={act.error} />
          </FormSection>
        </Form>
      </Stack>
    </Overlay>
  );
}
