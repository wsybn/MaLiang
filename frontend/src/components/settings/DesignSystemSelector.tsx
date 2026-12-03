import { LuChevronDown, LuPalette } from "react-icons/lu";
import { DesignSystem } from "../../types";
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectSeparator,
  SelectTrigger,
  SelectValue,
} from "../ui/select";

const NO_DESIGN_SYSTEM = "__none__";
const ADD_NEW = "__add_new__";
const MANAGE = "__manage__";

export interface DesignSystemSelectorProps {
  designSystems: DesignSystem[];
  selectedDesignSystemId: string | null;
  setSelectedDesignSystemId: (id: string | null) => void;
  onAddNew: () => void;
  onManage: () => void;
  disabled?: boolean;
  compact?: boolean;
}

function DesignSystemSelector({
  designSystems,
  selectedDesignSystemId,
  setSelectedDesignSystemId,
  onAddNew,
  onManage,
  disabled = false,
  compact = false,
}: DesignSystemSelectorProps) {
  const handleValueChange = (value: string) => {
    if (value === ADD_NEW) {
      onAddNew();
      return;
    }
    if (value === MANAGE) {
      onManage();
      return;
    }
    setSelectedDesignSystemId(value === NO_DESIGN_SYSTEM ? null : value);
  };

  const selectedDesignSystem = designSystems.find(
    (item) => item.id === selectedDesignSystemId
  );
  const hasSelection = selectedDesignSystem !== undefined;
  const triggerLabel = hasSelection
    ? `设计系统：${selectedDesignSystem.name}`
    : "添加设计系统";

  return (
    <Select
      value={selectedDesignSystemId ?? NO_DESIGN_SYSTEM}
      onValueChange={handleValueChange}
      disabled={disabled}
    >
      {compact ? (
        <SelectTrigger
          className={
            hasSelection
              ? "flex h-7 w-auto items-center gap-1.5 rounded-full border border-gray-200 bg-white px-2.5 py-0 text-xs font-medium text-gray-700 shadow-none hover:bg-gray-50 focus:ring-0 focus:ring-offset-0 dark:border-zinc-700 dark:bg-zinc-800 dark:text-zinc-200 dark:hover:bg-zinc-700 [&>svg:last-child]:hidden"
              : "flex h-7 w-7 items-center justify-center rounded-lg border-0 bg-transparent p-0 text-gray-400 shadow-none hover:bg-gray-100 hover:text-gray-600 focus:ring-0 focus:ring-offset-0 dark:text-zinc-500 dark:hover:bg-zinc-800 dark:hover:text-zinc-300 [&>svg:last-child]:hidden"
          }
          data-testid="design-system-select"
          aria-label={triggerLabel}
          title={triggerLabel}
        >
          <LuPalette className="h-3.5 w-3.5 shrink-0" />
          {hasSelection && (
            <>
              <span className="max-w-[120px] truncate">
                {selectedDesignSystem.name}
              </span>
              <LuChevronDown className="h-3 w-3 shrink-0 opacity-60" />
            </>
          )}
        </SelectTrigger>
      ) : hasSelection ? (
        <div className="grid grid-cols-3 items-center gap-4 text-sm">
          <span>设计系统：</span>
          <SelectTrigger
            className="col-span-2"
            aria-label={triggerLabel}
            data-testid="design-system-select"
          >
            <SelectValue placeholder="无设计系统" />
          </SelectTrigger>
        </div>
      ) : (
        <div className="flex justify-end text-xs">
          <SelectTrigger
            className="h-auto w-auto justify-start gap-1 border-0 bg-transparent px-0 py-0 text-gray-500 shadow-none hover:text-gray-700 focus:ring-0 focus:ring-offset-0 dark:text-zinc-400 dark:hover:text-zinc-200 [&>svg]:hidden"
            data-testid="design-system-select"
            aria-label={triggerLabel}
          >
            <span>＋ 添加设计系统</span>
          </SelectTrigger>
        </div>
      )}
      <SelectContent>
        <SelectGroup>
          <SelectItem value={NO_DESIGN_SYSTEM}>无设计系统</SelectItem>
          {designSystems.map((designSystem) => (
            <SelectItem key={designSystem.id} value={designSystem.id}>
              {designSystem.name}
            </SelectItem>
          ))}
        </SelectGroup>
        <SelectSeparator />
        <SelectGroup>
          <SelectItem value={ADD_NEW} data-testid="design-system-add-new">
            ＋ 新建设计系统…
          </SelectItem>
          {designSystems.length > 0 && (
            <SelectItem value={MANAGE} data-testid="design-system-manage">
              管理设计系统…
            </SelectItem>
          )}
        </SelectGroup>
      </SelectContent>
    </Select>
  );
}

export default DesignSystemSelector;
