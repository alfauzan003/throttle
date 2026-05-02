import type { CreatedKey } from "../api/types";

interface KeyCreatedModalProps {
  createdKey: CreatedKey;
  onClose: () => void;
}

export function KeyCreatedModal({ createdKey, onClose }: KeyCreatedModalProps) {
  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-6 backdrop-blur-sm">
      <div className="w-full max-w-xl rounded-3xl border border-stone-700 bg-[#111316] p-6 shadow-2xl">
        <div className="text-xs uppercase tracking-[0.25em] text-amber-400">Copy Now</div>
        <h2 className="mt-2 text-2xl font-semibold text-stone-100">This key will only be shown once</h2>
        <p className="mt-3 text-sm leading-6 text-stone-400">
          Store it somewhere safe before closing this dialog. After this moment, the dashboard will only show the prefix and last 4 characters.
        </p>

        <div className="mt-5 rounded-2xl border border-stone-800 bg-black/40 p-4 font-mono text-sm text-stone-100">
          {createdKey.plain}
        </div>

        <div className="mt-6 flex flex-wrap items-center gap-3">
          <button
            type="button"
            className="rounded-full bg-amber-400 px-4 py-2 text-sm font-medium text-stone-950 transition hover:bg-amber-300"
            onClick={() => navigator.clipboard.writeText(createdKey.plain)}
          >
            Copy key
          </button>
          <button
            type="button"
            className="rounded-full border border-stone-700 px-4 py-2 text-sm text-stone-300 transition hover:border-stone-500 hover:text-stone-100"
            onClick={onClose}
          >
            I stored it
          </button>
        </div>
      </div>
    </div>
  );
}
