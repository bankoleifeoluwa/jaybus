import { useState } from "react";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { Navigate, useLocation, useNavigate } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { Lock } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Field, Input } from "@/components/ui/input";
import { api, errorMessage } from "@/lib/api";
import type { Settings } from "@/lib/types";
import { useAuth } from "./auth";

export const loginSchema = z.object({
  email: z.string().trim().min(1, "Email is required").email("Enter a valid email address"),
  password: z.string().min(1, "Password is required"),
});
type LoginForm = z.infer<typeof loginSchema>;

export function LoginPage() {
  const { user, login } = useAuth();
  const navigate = useNavigate();
  const location = useLocation();
  const [error, setError] = useState<string | null>(null);
  const brand = useQuery({ queryKey: ["public-settings"], queryFn: () => api.get<Pick<Settings, "company_name" | "company_tagline" | "brand_color">>("/settings/public") });
  const form = useForm<LoginForm>({ resolver: zodResolver(loginSchema), defaultValues: { email: "", password: "" } });

  if (user) return <Navigate to={(location.state as { from?: string })?.from ?? "/"} replace />;

  const onSubmit = form.handleSubmit(async (v) => {
    setError(null);
    try {
      await login(v.email, v.password);
      navigate((location.state as { from?: string })?.from ?? "/", { replace: true });
    } catch (e) {
      setError(errorMessage(e));
    }
  });

  return (
    <div className="grid min-h-full lg:grid-cols-2">
      <div className="hidden flex-col justify-between bg-slate-900 p-10 text-slate-200 lg:flex">
        <div className="flex items-center gap-2 text-white">
          <div className="grid h-8 w-8 place-items-center rounded-md bg-primary font-bold">{brand.data?.company_name?.[0] ?? "P"}</div>
          <span className="font-semibold">{brand.data?.company_name ?? "Project Delivery"}</span>
        </div>
        <div>
          <p className="text-2xl font-semibold leading-snug text-white">Plan, execute and report on every project — with clients seeing exactly what you choose to share.</p>
          <p className="mt-3 text-sm text-slate-400">{brand.data?.company_tagline}</p>
        </div>
        <p className="text-xs text-slate-500">Authorised personnel only. Activity is logged.</p>
      </div>
      <div className="flex items-center justify-center p-6">
        <form onSubmit={onSubmit} className="w-full max-w-sm space-y-5" noValidate>
          <div>
            <div className="mb-4 grid h-10 w-10 place-items-center rounded-lg bg-blue-50 text-primary">
              <Lock className="h-5 w-5" />
            </div>
            <h1 className="text-xl font-semibold">Sign in</h1>
            <p className="text-sm text-muted-foreground">Use your company account.</p>
          </div>
          {error && (
            <div className="rounded-md border border-red-200 bg-red-50 px-3 py-2 text-sm text-red-700" role="alert">
              {error}
            </div>
          )}
          <Field label="Email" htmlFor="email" error={form.formState.errors.email?.message}>
            <Input id="email" type="email" autoComplete="username" autoFocus aria-invalid={!!form.formState.errors.email} {...form.register("email")} />
          </Field>
          <Field label="Password" htmlFor="password" error={form.formState.errors.password?.message}>
            <Input id="password" type="password" autoComplete="current-password" aria-invalid={!!form.formState.errors.password} {...form.register("password")} />
          </Field>
          <Button type="submit" className="w-full" loading={form.formState.isSubmitting}>
            Sign in
          </Button>
        </form>
      </div>
    </div>
  );
}
