import router from "@/router";
import api from "./api";
import Auth from "./auth";
import settings from "./settings";

// Microsoft login for "Link Microsoft account". Authorization code flow with PKCE and state;
// the code is exchanged by the backend (which holds the client secret).
const STATE_KEY = "mslink.state";
const VERIFIER_KEY = "mslink.verifier";
export const redirectUri = () => window.location.origin + "/minecraft";

const base64url = (bytes: Uint8Array) =>
    btoa(String.fromCharCode(...bytes))
        .replace(/\+/g, "-")
        .replace(/\//g, "_")
        .replace(/=+$/, "");

const randomString = (n = 32) => base64url(crypto.getRandomValues(new Uint8Array(n)));

const challenge = async (verifier: string) =>
    base64url(new Uint8Array(await crypto.subtle.digest("SHA-256", new TextEncoder().encode(verifier))));

export const microsoftConfigured = () => !!import.meta.env.VITE_MICROSOFT_CLIENT_ID;

export const login = async () => {
    const state = randomString();
    const verifier = randomString(48);
    sessionStorage.setItem(STATE_KEY, state);
    sessionStorage.setItem(VERIFIER_KEY, verifier);

    const url = new URL("https://login.microsoftonline.com/consumers/oauth2/v2.0/authorize");
    url.searchParams.append("client_id", import.meta.env.VITE_MICROSOFT_CLIENT_ID);
    url.searchParams.append("response_type", "code");
    url.searchParams.append("redirect_uri", redirectUri());
    url.searchParams.append("response_mode", "query");
    url.searchParams.append("scope", "XboxLive.signin");
    url.searchParams.append("state", state);
    url.searchParams.append("code_challenge", await challenge(verifier));
    url.searchParams.append("code_challenge_method", "S256");
    url.searchParams.append("prompt", "select_account");

    window.location.assign(url);
};

export type LinkOutcome = { ok: true; javaUnavailable?: string } | { ok: false; message: string };

export const completeLogin = async (): Promise<LinkOutcome | null> => {
    if (!Auth.isAuthenticated().value || !window.location.pathname.startsWith("/minecraft")) {
        return null;
    }
    const params = new URLSearchParams(window.location.search);
    const code = params.get("code");
    const error = params.get("error");
    if (!code && !error) {
        return null;
    }
    const expected = sessionStorage.getItem(STATE_KEY);
    const verifier = sessionStorage.getItem(VERIFIER_KEY) ?? "";
    sessionStorage.removeItem(STATE_KEY);
    sessionStorage.removeItem(VERIFIER_KEY);
    router.replace({ query: {} });

    if (error) {
        return { ok: false, message: params.get("error_description") ?? "Microsoft login was cancelled" };
    }
    if (!expected || params.get("state") !== expected) {
        return { ok: false, message: "The Microsoft login could not be verified, please try again" };
    }
    const r = await api.linkMinecraft(code!, verifier, redirectUri());
    if (!r.ok) {
        return { ok: false, message: r.error.message };
    }
    settings.value = r.data.settings;
    return { ok: true, javaUnavailable: r.data.javaUnavailable };
};

export const unlink = async (xuid: string) => {
    const r = await api.unlinkMinecraft(xuid);
    if (r.ok) {
        settings.value = r.data;
    }
    return r;
};

export default {};
