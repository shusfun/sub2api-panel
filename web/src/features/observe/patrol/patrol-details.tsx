import {api} from "@/lib/http";
import {count, date} from "@/lib/format";
import {moneyMicros} from "@/lib/money";
import {useResource} from "@/lib/requests";
import {patrolRunDetailSchema} from "@/schemas";
import {
  Badge, Button, CopyButton, InlineStack, InsetGroup, InsetRow, Overlay, Resource, Stack, withSiteKey,
} from "@/ui";
import {engineLabel, verdictBadge} from "./patrol-board";

export function PatrolRunDetailDialog({
  runID,
  siteKey = "",
  onClose,
}: {
  runID: number | undefined;
  siteKey?: string;
  onClose: () => void;
}) {
  const path = runID ? withSiteKey(`/patrol/runs/${runID}`, siteKey) : "";
  const detail = useResource(
    () => api(path, patrolRunDetailSchema, "GET"),
    `patrol-run:${path}`,
    Boolean(runID),
  );

  return (
    <Overlay
      open={Boolean(runID)}
      onClose={onClose}
      title="巡检请求详情"
      footer={
        <InlineStack>
          {detail?.value?.reply_excerpt ? <CopyButton value={detail.value.reply_excerpt} label="复制完整答复" /> : null}
          <Button variant="outline" onClick={onClose}>关闭</Button>
        </InlineStack>
      }
    >
      {runID && (
        <Resource state={detail}>
          {run => {
            const totalSec = run.duration_ms / 1000;
            const tps = totalSec > 0 && run.output_tokens > 0 ? (run.output_tokens / totalSec).toFixed(1) : "未知";
            const usd = moneyMicros(run.estimated_micros);
            return (
              <Stack>
                <div className="auth-inline-row">
                  <InlineStack wrap>
                    <Badge variant="tag">{run.site_name || run.site_key}</Badge>
                    <strong>{run.group_name}</strong>
                    {verdictBadge(run.verdict)}
                  </InlineStack>
                  <span className="muted text-fine weir-digits">{date(run.created_at)}</span>
                </div>
                <div className="text-body">{run.summary}</div>

                <div className="patrol-detail-grid">
                  <div className="patrol-metric-cell"><span>测试模型</span><strong>{run.model || "默认"}</strong></div>
                  <div className="patrol-metric-cell"><span>检测引擎</span><strong>{engineLabel(run.engine)}</strong></div>
                  <div className="patrol-metric-cell"><span>总耗时 / 首字</span><strong>{totalSec.toFixed(1)}s · {run.ttft_ms > 0 ? `${run.ttft_ms}ms` : "未知"}</strong></div>
                  <div className="patrol-metric-cell"><span>输入 Token</span><strong>{count.format(run.input_tokens)}</strong></div>
                  <div className="patrol-metric-cell"><span>输出 / 推理 Token</span><strong>{count.format(run.output_tokens)} / {count.format(run.reasoning_tokens)}</strong></div>
                  <div className="patrol-metric-cell"><span>缓存输入 Token</span><strong>{count.format(run.cached_tokens)}</strong></div>
                  <div className="patrol-metric-cell"><span>平均 TPS</span><strong>{tps}</strong></div>
                  <div className="patrol-metric-cell"><span>预估费用</span><strong>{usd}</strong></div>
                  <div className="patrol-metric-cell"><span>窗口活跃用户</span><strong>{count.format(run.active_users)} 人（{count.format(run.window_requests)} 次请求）</strong></div>
                </div>

                {run.predicted_model && (
                  <InsetGroup>
                    <InsetRow label="指纹最接近模型"><span>{run.predicted_model}</span></InsetRow>
                    {run.confidence !== null && run.confidence !== undefined && (
                      <InsetRow label="参考库校准置信度"><span className="weir-digits">{`${(run.confidence * 100).toFixed(1)}%`}</span></InsetRow>
                    )}
                  </InsetGroup>
                )}

                {run.reply_excerpt && <div className="patrol-reply-box">{run.reply_excerpt}</div>}
              </Stack>
            );
          }}
        </Resource>
      )}
    </Overlay>
  );
}
