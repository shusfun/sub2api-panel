import {useEffect, useRef, useState} from "react";
import {z} from "zod";
import {cn} from "cn";

export type CaptchaFrameConfig = {
  provider: "turnstile" | "tencent" | "aliyun";
  key: string;
  prefix?: string;
  region?: string;
};

export function CaptchaFrame({
  config,
  onProof,
  className,
  title = "人机验证",
}: {
  config: CaptchaFrameConfig;
  onProof: (token: string, randstr: string) => void;
  className?: string;
  title?: string;
}) {
  const frameRef = useRef<HTMLIFrameElement>(null);
  const [channel] = useState(() => crypto.randomUUID());

  useEffect(() => {
    const schema = z.object({
      channel: z.literal(channel),
      token: z.string().max(12000),
      randstr: z.string().max(300),
    });
    const receive = (event: MessageEvent<unknown>) => {
      if (event.source !== frameRef.current?.contentWindow || event.origin !== "null") return;
      const result = schema.safeParse(event.data);
      if (result.success) {
        onProof(result.data.token, result.data.randstr);
      }
    };
    window.addEventListener("message", receive);
    return () => window.removeEventListener("message", receive);
  }, [channel, onProof]);

  return (
    <div className={cn("weir-captcha-wrap", className)}>
      <iframe
        ref={frameRef}
        className="weir-captcha-frame"
        title={title}
        sandbox="allow-scripts allow-forms allow-popups"
        src="/verification.html"
        onLoad={() => {
          frameRef.current?.contentWindow?.postMessage({channel, options: config}, "*");
        }}
      />
    </div>
  );
}
