export {StandaloneAuthShell, AgreementOverlay, safeLogoUrl} from "./auth-shell";
export {StandaloneLoginPage} from "./login-page";
export {StandaloneRegisterPage, type PendingRegistrationDraft} from "./register-page";
export {StandaloneEmailVerifyPage} from "./email-verify-page";
export {StandaloneForgotPasswordPage, StandaloneResetPasswordPage} from "./password-pages";
export {StandaloneOAuthCallbackPage} from "./oauth-callback-page";
export {
  StandaloneDingTalkEmailCompletionPage,
  type PendingOAuthEmailState,
} from "./oauth-email-completion";
export {StandaloneMCPAuthorizePage} from "./mcp-authorize-page";
export * from "./logic";
