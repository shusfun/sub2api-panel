import {z} from "zod";

export const affiliateUserRow = z.object({
  user_id: z.number(),
  email: z.string(),
  username: z.string(),
  aff_code: z.string(),
  aff_code_custom: z.boolean(),
  aff_rebate_rate_percent: z.number().nullish(),
  aff_count: z.number(),
}).strict();

export const affiliateInviteRow = z.object({
  inviter_id: z.number(),
  inviter_email: z.string(),
  inviter_username: z.string(),
  invitee_id: z.number(),
  invitee_email: z.string(),
  invitee_username: z.string(),
  aff_code: z.string(),
  total_rebate_micros: z.number().int().safe(),
  created_at: z.string(),
}).strict();

export const affiliateRebateRow = z.object({
  order_id: z.number().nullable(),
  out_trade_no: z.string(),
  inviter_id: z.number(),
  inviter_email: z.string(),
  inviter_username: z.string(),
  invitee_id: z.number().nullable(),
  invitee_email: z.string(),
  invitee_username: z.string(),
  order_amount_micros: z.number().int().safe().nullable(),
  pay_amount_micros: z.number().int().safe().nullable(),
  currency: z.string().optional(),
  rebate_amount_micros: z.number().int().safe(),
  payment_type: z.string(),
  order_status: z.string(),
  created_at: z.string(),
}).strict();

export const affiliateTransferRow = z.object({
  ledger_id: z.number(),
  action: z.string(),
  user_id: z.number(),
  user_email: z.string(),
  username: z.string(),
  amount_micros: z.number().int().safe(),
  available_quota_after_micros: z.number().int().safe().nullish(),
  snapshot_available: z.boolean(),
  created_at: z.string(),
}).strict();

export const affiliateOverview = z.object({
  user_id: z.number(),
  email: z.string(),
  username: z.string(),
  aff_code: z.string(),
  rebate_rate_percent: z.number(),
  invited_count: z.number(),
  rebated_invitee_count: z.number(),
  available_quota_micros: z.number().int().safe(),
  history_quota_micros: z.number().int().safe(),
}).strict();

export const affiliateWithdrawResult = z.object({
  ledger_id: z.number(),
  amount_micros: z.number().int().safe(),
  available_quota_after_micros: z.number().int().safe(),
}).strict();
export const affiliateBatchResult = z.object({affected: z.number()});
