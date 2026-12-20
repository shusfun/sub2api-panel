import {useState} from "react";
import {api} from "@/lib/http";
import {useAction} from "@/lib/requests";
import {fleetSitePairingSchema, type FleetSitePairing} from "@/schemas/fleet-sites";
import {Button, CopyValue, ErrorLine, Feedback, FormActions, InsetGroup, InsetRow, Overlay} from "@/ui";
import {formatExpiry} from "../shared";

export function SitePairingDialog({
  open,
  onClose,
}: {
  open: boolean;
  onClose: () => void;
}) {
  const action = useAction();
  const [result, setResult] = useState<FleetSitePairing>();

  const generate = () => void action.run(async () => {
    const res = await api("/fleet/sites/pairing", fleetSitePairingSchema, "POST", {});
    setResult(res);
  });

  const handleClose = () => {
    if (action.busy) return;
    setResult(undefined);
    action.clearError();
    onClose();
  };

  return (
    <Overlay
      open={open}
      onClose={handleClose}
      title="配对新站点"
      busy={action.busy}
      footer={
        <FormActions>
          <Button variant="ghost" disabled={action.busy} onClick={handleClose}>关闭</Button>
          <Button busy={action.busy} onClick={generate}>
            {result ? "重新生成凭证" : "生成配对命令"}
          </Button>
        </FormActions>
      }
    >
      <Feedback>
        生成 30 分钟有效的一次性配对命令，在目标站点主机执行即可安装并主动连接中控台。站点无需开放公网管理端口，管理密钥仅保留在站点本机。
      </Feedback>
      <ErrorLine value={action.error} />
      {result && (
        <InsetGroup title="一次性配对命令">
          <InsetRow label="有效期至">{formatExpiry(result.expires_at)}</InsetRow>
          <InsetRow label="在站点主机执行" vertical>
            <div className="fleet-code-box">
              <CopyValue value={result.command} label="配对命令" />
            </div>
          </InsetRow>
        </InsetGroup>
      )}
    </Overlay>
  );
}
