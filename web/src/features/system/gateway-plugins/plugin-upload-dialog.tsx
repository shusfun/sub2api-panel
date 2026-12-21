import {useState} from "react";
import {Upload} from "lucide-react";
import {uploadMultipart} from "@/lib/http";
import {gatewayPluginSchema} from "@/schemas";
import {useAction} from "@/lib/requests";
import {Badge, Button, ErrorLine, FilePicker, Overlay, Stack, StepUpDialog, toast} from "@/ui";

const MAX_PLUGIN_BYTES = 64 * 1024 * 1024;

function validatePluginFile(file?: File): string {
  if (!file) return "";
  if (!file.name.toLowerCase().endsWith(".s2plugin")) {
    return "仅支持 .s2plugin 扩展名的插件包。";
  }
  if (file.size <= 4) {
    return "插件包为空或已损坏。";
  }
  if (file.size > MAX_PLUGIN_BYTES) {
    return "插件包超过 64 MiB 上限。";
  }
  return "";
}

export function PluginUploadDialog({
  siteKey,
  onClose,
  onUploaded,
}: {
  siteKey: string;
  onClose: () => void;
  onUploaded: () => void;
}) {
  const [files, setFiles] = useState<File[]>([]);
  const [progress, setProgress] = useState(0);
  const [confirmOpen, setConfirmOpen] = useState(false);
  const act = useAction();

  const file = files[0];
  const validationError = validatePluginFile(file);

  const doUpload = (totp: string) => {
    if (!file || validationError) return;
    void act.run(async () => {
      const form = new FormData();
      form.append("plugin", file);
      if (totp) form.append("totp", totp);
      const qs = siteKey ? `?site_key=${encodeURIComponent(siteKey)}` : "";
      await uploadMultipart(`/admin/gateway-plugins/upload${qs}`, form, gatewayPluginSchema, setProgress);
      toast(`已上传插件包 ${file.name}`);
      setConfirmOpen(false);
      onUploaded();
    });
  };

  return (
    <>
      <Overlay
        open
        title="上传网关插件"
        busy={act.busy}
        onClose={onClose}
        footer={
          <>
            <Button variant="outline" disabled={act.busy} onClick={onClose}>取消</Button>
            <Button
              disabled={!file || Boolean(validationError) || act.busy}
              busy={act.busy}
              onClick={() => setConfirmOpen(true)}
            >
              <Upload aria-hidden />验证并上传
            </Button>
          </>
        }
      >
        <Stack>
          <FilePicker
            name="plugin"
            accept=".s2plugin"
            maxBytes={MAX_PLUGIN_BYTES}
            maxFiles={1}
            hint="拖放或选择 .s2plugin 文件（单文件上限 64 MiB）"
            value={files}
            disabled={act.busy}
            onChange={next => {
              setFiles(next);
              setProgress(0);
              act.clearError();
            }}
          />
          {file && !validationError && (
            <Badge variant="soft" tone="ok">校验通过：{(file.size / 1024).toFixed(1)} KiB</Badge>
          )}
          {validationError && (
            <Badge variant="soft" tone="bad">{validationError}</Badge>
          )}
          {act.busy && (
            <div>
              <div className="muted text-fine">上传进度：{progress}%</div>
              <progress className="plugin-upload-progress" max={100} value={progress} />
            </div>
          )}
          <ErrorLine value={act.fieldErrors.plugin || act.error} />
        </Stack>
      </Overlay>

      {confirmOpen && (
        <StepUpDialog
          open
          title="上传并安装插件"
          description={file ? `即将上传 ${file.name} 到目标站点。` : undefined}
          actionLabel="上传"
          busy={act.busy}
          error={act.fieldErrors.plugin || act.error}
          fieldErrors={act.fieldErrors}
          onClose={() => setConfirmOpen(false)}
          onConfirm={({totp}) => doUpload(totp)}
        />
      )}
    </>
  );
}
