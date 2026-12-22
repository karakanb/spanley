import { NativeSelect } from '@/components/ui/native-select';
import { DIMENSION_LABELS, DIMENSIONS, type Dimension } from '@/lib/analytics';

export function CompactSelect<T extends string>({
    label,
    value,
    options,
    onChange,
}: {
    label: string;
    value: T;
    options: { value: T; label: string }[];
    onChange: (value: T) => void;
}) {
    return (
        <label className="flex items-center gap-2 text-xs text-muted-foreground">
            {label}
            <NativeSelect
                value={value}
                onChange={(e) => onChange(e.target.value as T)}
                className="[&>select]:h-8 [&>select]:text-xs [&>select]:text-foreground"
            >
                {options.map((o) => (
                    <option key={o.value} value={o.value}>
                        {o.label}
                    </option>
                ))}
            </NativeSelect>
        </label>
    );
}

export const dimensionOptions = (except?: Dimension) =>
    DIMENSIONS.filter((d) => d !== except).map((d) => ({ value: d, label: DIMENSION_LABELS[d] }));
