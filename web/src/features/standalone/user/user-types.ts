import type {z} from "zod";
import {userWindowProgressSchema} from "@/schemas/user";

export {
  userAnnouncementsListSchema,
  userChannelsListSchema,
  userGroupSchema,
  userGroupsListSchema,
  userKeyCreatedSchema,
  userKeyPageSchema,
  userKeySchema,
  userMessageSchema,
  userProfileSchema,
  userRedeemCodeSchema,
  userRedeemHistorySchema,
  userSubscriptionProgressListSchema,
  userSubscriptionsListSchema,
  userSuccessSchema,
  userTOTPSetupSchema,
  userTOTPStatusSchema,
  userTOTPVerificationMethodSchema,
  userUsageLogSchema,
  userUsagePageSchema,
  userUsageStatsSchema,
  userUsageTrendSchema,
  type UserAnnouncement,
  type UserGroup,
  type UserKey,
  type UserProfile,
  type UserRedeemCode,
  type UserTOTPSetup,
  type UserTOTPVerificationMethod,
  type UserUsageLog,
} from "@/schemas/user";

export type UserWindowProgressItem = z.infer<typeof userWindowProgressSchema>;
