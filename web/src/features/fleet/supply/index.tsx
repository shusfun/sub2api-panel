import {EmptyState} from "@/ui";

export function SupplyPage() {
  return (
    <div className="fleet-page">
      <EmptyState
        title="货源管理即将就绪"
        description="供应商、上游账号与分组双视图由任务 F2 接入。"
      />
    </div>
  );
}
