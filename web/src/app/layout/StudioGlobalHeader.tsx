import "./studio-global-header.css";
import { ThemeToggle } from "@fpl/theme/react";

export function StudioGlobalHeader() {
  return (
    <header className="studio-panel studio-global-header">
      <div className="studio-header-theme">
        <span>外观</span>
        <ThemeToggle />
      </div>
    </header>
  );
}

export function WorkshopUtilities() {
  return (
    <div className="studio-workshop-utilities">
      <div className="studio-header-theme">
        <ThemeToggle compact />
      </div>
    </div>
  );
}
