import {useId, useState} from "react";
import {z} from "zod";
import {api} from "@/lib/http";
import {useAction} from "@/lib/requests";
import {adminSubscriptionRow} from "@/schemas";
import {
  Button, ErrorLine, Field, Form, FormGrid, GroupDialog, Input,
  Overlay, UserSelect, toast, useSiteKey, withSiteKey,
} from "@/ui";

export function AssignSubscriptionDialog({
  open,
  revision,
  onClose,
  onSaved,
  fixedUserID,
  selectedUserIDs,
}: {
  open: boolean;
  revision: number;
  onClose: () => void;
  onSaved: () => void;
  fixedUserID?: number;
  selectedUserIDs?: readonly number[];
}) {
  return open ? (
    <AssignSubscriptionForm
      revision={revision}
      fixedUserID={fixedUserID}
      selectedUserIDs={selectedUserIDs}
      onClose={onClose}
      onSaved={onSaved}
    />
  ) : null;
}

function AssignSubscriptionForm({
  revision,
  onClose,
  onSaved,
  fixedUserID,
  selectedUserIDs,
}: {
  revision: number;
  onClose: () => void;
  onSaved: () => void;
  fixedUserID?: number;
  selectedUserIDs?: readonly number[];
}) {
  const siteKey = useSiteKey();
  const [userID, setUserID] = useState("");
  const op = useAction();
  const bulk = (selectedUserIDs?.length ?? 0) > 0;
  return (
    <GroupDialog
      title={bulk ? `批量分配订阅（已选 ${selectedUserIDs?.length} 位用户）` : "分配订阅"}
      source={{subscriptionOnly: true, revision}}
      activeOnly
      onClose={onClose}
      applyLabel={bulk ? "批量开通" : "开通订阅"}
      applyDisabled={!bulk && !fixedUserID && !userID}
      busy={op.busy}
      error={op.error}
      onApply={([groupID], fields) => void op.run(async () => {
        const validity_days = Number(fields.get("validity_days"));
        const notes = String(fields.get("notes") ?? "").trim();
        if (bulk && selectedUserIDs) {
          const result = await api(withSiteKey("/admin/subscriptions/bulk-assign", siteKey), z.object({success_count: z.number(), failed_count: z.number()}), "POST", {
            user_ids: selectedUserIDs,
            group_id: groupID,
            validity_days,
            notes,
          });
          if (result.failed_count > 0) {
            toast(`已分配 ${result.success_count} 位，失败 ${result.failed_count} 位`);
          }
        } else {
          await api(withSiteKey("/admin/subscriptions/assign", siteKey), adminSubscriptionRow, "POST", {
            user_id: fixedUserID ?? Number(userID),
            group_id: groupID,
            validity_days,
            notes,
          });
        }
        onSaved();
      })}
    >
      {!bulk && !fixedUserID && <Field label="目标用户"><UserSelect value={userID} placeholder="搜索用户邮箱…" clearable={false} onChange={setUserID} /></Field>}
      <FormGrid>
        <Field label="有效天数"><Input name="validity_days" type="number" min="1" max="3650" defaultValue="30" required /></Field>
        <Field label="备注（选填）"><Input name="notes" maxLength={200} /></Field>
      </FormGrid>
    </GroupDialog>
  );
}

export function ExtendSubscription({id, onClose, onSaved}: {id: number; onClose: () => void; onSaved: () => void}) {
  const siteKey = useSiteKey();
  const formID = useId();
  const op = useAction();
  return (
    <Overlay
      open
      title="订阅续期"
      onClose={onClose}
      busy={op.busy}
      footer={<><Button variant="outline" onClick={onClose}>取消</Button><Button type="submit" form={formID} busy={op.busy}>确认续期</Button></>}
    >
      <Form
        id={formID}
        busy={op.busy}
        onSubmit={event => {
          const days = Number(new FormData(event.currentTarget).get("days"));
          void op.run(async () => { await api(withSiteKey(`/admin/subscriptions/${id}/extend`, siteKey), adminSubscriptionRow, "POST", {days}); onSaved(); });
        }}
      >
        <Field label="续期天数"><Input name="days" type="number" min="1" max="3650" defaultValue="30" required /></Field>
        <ErrorLine value={op.error} />
      </Form>
    </Overlay>
  );
}
