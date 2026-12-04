import { useEffect, useRef, useState } from "react";
import { useNavigate } from "react-router-dom";
import { KeyRound, Loader2, ShieldAlert } from "lucide-react";
import { ApiError, portalApi } from "@/lib/api";
import { Button } from "@/components/ui/button";
import { Field, Input } from "@/components/ui/input";

const MESSAGES: Record<string, string> = {
  INVALID_LINK: "This project link is not valid. Please check you copied the complete link.",
  LINK_REVOKED: "This project link has been revoked. Please contact your project manager for a new link.",
  LINK_EXPIRED: "This project link has expired. Please contact your project manager for a new link.",
  TOO_MANY_ATTEMPTS: "Too many attempts. Please wait 15 minutes and try again.",
  RATE_LIMITED: "Too many attempts. Please wait a minute and try again.",
};

/**
 * Secure token exchange: the token lives in the URL fragment (never sent to servers or logged), is POSTed once to
 * the exchange endpoint, then removed from the address bar and browser history. Access continues via an HttpOnly
 * session cookie.
 */
export default function SharePage() {
  const navigate = useNavigate();
  const token = useRef<string>("");
  const [state, setState] = useState<"working" | "password" | "error">("working");
  const [error, setError] = useState("");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);

  const exchange = async (pw?: string) => {
    setBusy(true);
    try {
      await portalApi.post("/access/exchange", { token: token.current, password: pw });
      token.current = "";
      navigate("/portal", { replace: true });
    } catch (e) {
      const code = e instanceof ApiError ? e.code : "";
      if (code === "PASSWORD_REQUIRED") setState("password");
      else if (code === "INVALID_PASSWORD") {
        setState("password");
        setError("The password is incorrect.");
      } else {
        setState("error");
        setError(MESSAGES[code] ?? "We could not open this project link. Please try again later.");
      }
    } finally {
      setBusy(false);
    }
  };

  useEffect(() => {
    token.current = window.location.hash.replace(/^#/, "");
    window.history.replaceState(null, "", "/share"); // strip the secret from the URL immediately
    if (!token.current) {
      setState("error");
      setError("No project link was provided.");
      return;
    }
    exchange();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  return (
    <div className="grid min-h-full place-items-center bg-gradient-to-b from-slate-50 to-slate-100 p-6">
      <div className="w-full max-w-sm rounded-2xl border bg-white p-8 text-center shadow-sm">
        {state === "working" && (
          <>
            <Loader2 className="mx-auto h-8 w-8 animate-spin text-primary" />
            <p className="mt-4 text-sm text-muted-foreground">Opening your secure project portal…</p>
          </>
        )}
        {state === "password" && (
          <form onSubmit={(e) => { e.preventDefault(); setError(""); exchange(password); }} className="space-y-4 text-left">
            <div className="text-center">
              <div className="mx-auto mb-3 grid h-10 w-10 place-items-center rounded-full bg-blue-50 text-primary"><KeyRound className="h-5 w-5" /></div>
              <h1 className="text-lg font-semibold">Password required</h1>
              <p className="text-sm text-muted-foreground">This project link is protected. Enter the password your project manager shared with you.</p>
            </div>
            <Field label="Password" htmlFor="pw" error={error}>
              <Input id="pw" type="password" autoFocus value={password} onChange={(e) => setPassword(e.target.value)} />
            </Field>
            <Button type="submit" className="w-full" loading={busy} disabled={!password}>Open project</Button>
          </form>
        )}
        {state === "error" && (
          <>
            <div className="mx-auto mb-3 grid h-10 w-10 place-items-center rounded-full bg-red-50 text-red-600"><ShieldAlert className="h-5 w-5" /></div>
            <h1 className="text-lg font-semibold">Unable to open project</h1>
            <p className="mt-2 text-sm text-muted-foreground">{error}</p>
          </>
        )}
      </div>
    </div>
  );
}
