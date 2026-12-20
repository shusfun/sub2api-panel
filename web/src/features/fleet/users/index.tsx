import {EmptyState} from "@/ui";

export function UsersPage() {
  return (
    <div className="fleet-page">
      <EmptyState
        title="用户管理即将就绪"
        description="跨站用户目录与批量操作由任务 F2 接入。"
      />
    </div>
  );
}
