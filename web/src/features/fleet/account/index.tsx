import {EmptyState} from "@/ui";

export function AccountDetailPage() {
  return (
    <div className="fleet-page">
      <EmptyState
        title="上游账号详情即将就绪"
        description="账号概览、接入、模型映射、调度与账本页签由任务 F2 接入。"
      />
    </div>
  );
}
