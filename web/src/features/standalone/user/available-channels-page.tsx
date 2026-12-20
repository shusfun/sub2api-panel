import {api} from "@/lib/http";
import {useResource} from "@/lib/requests";
import {userChannelsListSchema} from "@/schemas/user";
import {
  Badge,
  EmptyState,
  InlineStack,
  InsetGroup,
  InsetRow,
  PlatformBadge,
  Resource,
  Stack,
} from "@/ui";
import {formatSubscriptionTypeLabel, formatUserMoney} from "./logic";

function formatModelPricingText(pricing: {
  input_price: number | null;
  output_price: number | null;
  per_request_price: number | null;
} | null): string {
  if (!pricing) return "按分组费率计费";
  if (pricing.per_request_price !== null) {
    return `${formatUserMoney(pricing.per_request_price, true)} / 次`;
  }
  return `输入 ${formatUserMoney(pricing.input_price, true)} · 输出 ${formatUserMoney(pricing.output_price, true)}`;
}

export function StandaloneUserAvailableChannelsPage() {
  const channelsState = useResource(
    () => api("/user/channels", userChannelsListSchema),
    "standalone-user-channels",
  );

  return (
    <div className="fleet-page">
      <header className="fleet-page-head">
        <div className="fleet-page-titles">
          <h1>可用渠道</h1>
          <p className="fleet-page-summary">
            当前账号可用的上游渠道、分组倍率及支持模型定价。
          </p>
        </div>
      </header>

      <Resource state={channelsState}>
        {data => data.items.length === 0 ? (
          <EmptyState title="暂无可用渠道" description="当前站点尚未配置面向用户展示的可用渠道。" />
        ) : (
          <Stack>
            {data.items.map(channel => (
              <section key={channel.name} className="fleet-card fleet-card-pad" aria-label={channel.name}>
                <Stack>
                  <div>
                    <h2>{channel.name}</h2>
                    {channel.description && (
                      <p className="fleet-sec-hint">{channel.description}</p>
                    )}
                  </div>
                  {channel.platforms.map(pf => (
                    <InsetGroup
                      key={`${channel.name}:${pf.platform}`}
                      inset
                      title={
                        <InlineStack density="compact" wrap>
                          <PlatformBadge platform={pf.platform} />
                          {pf.groups.map(group => (
                            <Badge key={group.id} variant="soft" tone="neutral">
                              {group.name} · {group.rate_multiplier}x · {formatSubscriptionTypeLabel(group.subscription_type)}
                              {group.peak_rate_enabled ? ` · 高峰 ${group.peak_rate_multiplier}x` : ""}
                            </Badge>
                          ))}
                        </InlineStack>
                      }
                    >
                      {pf.supported_models.length === 0 ? (
                        <InsetRow label="支持模型">—</InsetRow>
                      ) : (
                        pf.supported_models.map(model => (
                          <InsetRow key={`${pf.platform}:${model.name}`} label={model.name}>
                            {formatModelPricingText(model.pricing)}
                          </InsetRow>
                        ))
                      )}
                    </InsetGroup>
                  ))}
                </Stack>
              </section>
            ))}
          </Stack>
        )}
      </Resource>
    </div>
  );
}
