import logo from "@/assets/jaybus-logo.jpg";
import { cn } from "@/lib/utils";

/** The company logo. It has a white background, so it always sits on a white rounded tile (also on dark areas). */
export function BrandLogo({ name = "Jaybus", className }: { name?: string; className?: string }) {
  return <img src={logo} alt={`${name} logo`} className={cn("shrink-0 rounded-md bg-white object-contain p-0.5", className)} />;
}
