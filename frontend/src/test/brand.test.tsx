import { describe, expect, it } from "vitest";
import { render, screen } from "@testing-library/react";
import { BrandLogo } from "@/components/common/BrandLogo";

describe("brand logo", () => {
  it("shows the company logo with an accessible name", () => {
    render(<BrandLogo name="Jaybus" className="h-9 w-9" />);
    const img = screen.getByRole("img", { name: "Jaybus logo" });
    expect(img).toHaveAttribute("src");
    expect(img.getAttribute("src")).toMatch(/jaybus-logo/);
    expect(img).toHaveClass("bg-white"); // white tile so the logo's white background looks intentional on dark areas
  });

  it("defaults to the Jaybus name", () => {
    render(<BrandLogo />);
    expect(screen.getByAltText("Jaybus logo")).toBeInTheDocument();
  });
});
