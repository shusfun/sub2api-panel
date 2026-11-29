import {api} from "@/lib/http";
import {configSchema, patrolBoardSchema} from "@/schemas";

// 插件沙箱只读桥接：仅按声明权限暴露脱敏公开数据，绝不下发任何凭据或私有令牌。
export async function readPluginScope(scope: string): Promise<unknown> {
  switch (scope) {
    case "public:config":
    case "site:config": {
      const cfg = await api("/config", configSchema, "GET", undefined, false);
      return {site_name: cfg.site_name, site_subtitle: cfg.site_subtitle, doc_url: cfg.doc_url};
    }
    case "public:patrol":
    case "patrol:read":
      return api("/patrol/public", patrolBoardSchema, "GET", undefined, false);
    default:
      throw new Error("不支持的只读作用域：" + scope);
  }
}
