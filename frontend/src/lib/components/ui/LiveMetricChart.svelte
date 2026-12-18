<script lang="ts">
	export interface MetricPoint {
		label: string;
		value: number;
	}

	interface Props {
		title: string;
		valueLabel: string;
		subtitle?: string;
		points: MetricPoint[];
		unit?: string;
		tone?: 'primary' | 'info' | 'success' | 'warning' | 'danger';
		fixedMin?: number;
		fixedMax?: number;
		compact?: boolean;
	}

	let {
		title,
		valueLabel,
		subtitle = '',
		points,
		unit = '',
		tone = 'primary',
		fixedMin,
		fixedMax,
		compact = false
	}: Props = $props();

	let hoveredIndex = $state<number | null>(null);
	const gradientId = `rt-chart-grad-${Math.random().toString(36).slice(2, 9)}`;

	const CHART_W = 360;
	const CHART_H = $derived(compact ? 72 : 112);
	const PAD_TOP = 10;
	const PAD_BOTTOM = 8;

	const strokeVar = $derived(
		tone === 'info'
			? 'var(--info)'
			: tone === 'success'
				? 'var(--success)'
				: tone === 'warning'
					? 'var(--warning)'
					: tone === 'danger'
						? 'var(--danger)'
						: 'var(--primary)'
	);

	const stats = $derived.by(() => {
		if (points.length === 0) {
			return { min: 0, max: 1, peak: 0, latest: 0 };
		}
		let min = Number.POSITIVE_INFINITY;
		let max = Number.NEGATIVE_INFINITY;
		for (const p of points) {
			if (p.value < min) min = p.value;
			if (p.value > max) max = p.value;
		}
		const resolvedMin = fixedMin !== undefined ? fixedMin : Math.min(0, min);
		const resolvedMax =
			fixedMax !== undefined ? fixedMax : max === resolvedMin ? resolvedMin + 1 : max * 1.12;
		return {
			min: resolvedMin,
			max: resolvedMax,
			peak: max,
			latest: points[points.length - 1]?.value ?? 0
		};
	});

	const coords = $derived.by(() => {
		if (points.length === 0) return [];
		const usableH = Math.max(1, CHART_H - PAD_TOP - PAD_BOTTOM);
		const span = Math.max(0.0001, stats.max - stats.min);
		const count = points.length;
		return points.map((p, idx) => {
			const x = count === 1 ? CHART_W : (idx / (count - 1)) * CHART_W;
			const ratio = Math.max(0, Math.min(1, (p.value - stats.min) / span));
			const y = PAD_TOP + (1 - ratio) * usableH;
			return { x, y, label: p.label, value: p.value };
		});
	});

	const linePath = $derived.by(() => {
		if (coords.length === 0) return '';
		if (coords.length === 1) {
			const y = coords[0].y;
			return `M 0 ${y.toFixed(1)} L ${CHART_W} ${y.toFixed(1)}`;
		}
		return coords
			.map((pt, idx) => `${idx === 0 ? 'M' : 'L'} ${pt.x.toFixed(1)} ${pt.y.toFixed(1)}`)
			.join(' ');
	});

	const areaPath = $derived.by(() => {
		if (!linePath) return '';
		const baseline = CHART_H - PAD_BOTTOM;
		if (coords.length === 1) {
			return `${linePath} L ${CHART_W} ${baseline} L 0 ${baseline} Z`;
		}
		const first = coords[0];
		const last = coords[coords.length - 1];
		return `${linePath} L ${last.x.toFixed(1)} ${baseline} L ${first.x.toFixed(1)} ${baseline} Z`;
	});

	const hoveredPoint = $derived(
		hoveredIndex !== null && hoveredIndex >= 0 && hoveredIndex < coords.length
			? coords[hoveredIndex]
			: null
	);

	function formatValue(val: number): string {
		if (!Number.isFinite(val)) return '0';
		const formatted = Math.abs(val) >= 100 ? Math.round(val).toLocaleString() : val.toFixed(1);
		return unit ? `${formatted} ${unit}` : formatted;
	}

	function handlePointerMove(event: PointerEvent) {
		if (coords.length === 0) return;
		const svg = event.currentTarget as SVGSVGElement;
		const rect = svg.getBoundingClientRect();
		if (rect.width <= 0) return;
		const relX = Math.max(0, Math.min(1, (event.clientX - rect.left) / rect.width));
		hoveredIndex = Math.round(relX * (coords.length - 1));
	}
</script>

<div class="flex flex-col rounded-lg border bg-[var(--surface-raised)] {compact ? 'p-3' : 'p-4'}">
	<div class="flex items-start justify-between gap-2">
		<div class="min-w-0">
			<div class="text-muted-foreground text-[11px] font-semibold">{title}</div>
			<div class="mt-0.5 flex items-baseline gap-2">
				<span
					class="font-mono font-bold tracking-tight tabular-nums {compact
						? 'text-[16px]'
						: 'text-[20px]'}"
				>
					{hoveredPoint ? formatValue(hoveredPoint.value) : valueLabel}
				</span>
				{#if hoveredPoint}
					<span class="text-muted-foreground font-mono text-[10.5px] tabular-nums">
						{hoveredPoint.label}
					</span>
				{/if}
			</div>
		</div>
		<div class="text-muted-foreground shrink-0 text-right font-mono text-[10.5px] tabular-nums">
			{#if points.length > 0}
				<div>Peak {formatValue(stats.peak)}</div>
			{/if}
			{#if subtitle}
				<div class="mt-0.5 max-w-[160px] truncate" title={subtitle}>{subtitle}</div>
			{/if}
		</div>
	</div>

	<div class="relative mt-2.5 w-full">
		<svg
			viewBox={`0 0 ${CHART_W} ${CHART_H}`}
			preserveAspectRatio="none"
			class="block w-full overflow-visible {compact ? 'h-[72px]' : 'h-[112px]'}"
			role="img"
			aria-label={`${title}: ${valueLabel}`}
			onpointermove={handlePointerMove}
			onpointerleave={() => (hoveredIndex = null)}
		>
			<defs>
				<linearGradient id={gradientId} x1="0" y1="0" x2="0" y2="1">
					<stop offset="0%" stop-color={strokeVar} stop-opacity="0.24" />
					<stop offset="100%" stop-color={strokeVar} stop-opacity="0.01" />
				</linearGradient>
			</defs>

			<!-- Subtle horizontal guide lines -->
			{#each [0.25, 0.5, 0.75] as frac (frac)}
				<line
					x1="0"
					y1={PAD_TOP + frac * (CHART_H - PAD_TOP - PAD_BOTTOM)}
					x2={CHART_W}
					y2={PAD_TOP + frac * (CHART_H - PAD_TOP - PAD_BOTTOM)}
					stroke="var(--border)"
					stroke-dasharray="3 3"
					stroke-width="1"
					vector-effect="non-scaling-stroke"
				/>
			{/each}

			{#if areaPath}
				<path d={areaPath} fill={`url(#${gradientId})`} />
				<path
					d={linePath}
					fill="none"
					stroke={strokeVar}
					stroke-width="2"
					stroke-linejoin="round"
					stroke-linecap="round"
					vector-effect="non-scaling-stroke"
				/>
			{/if}

			{#if hoveredPoint}
				<line
					x1={hoveredPoint.x}
					y1={PAD_TOP}
					x2={hoveredPoint.x}
					y2={CHART_H - PAD_BOTTOM}
					stroke="var(--border-strong)"
					stroke-width="1"
					stroke-dasharray="2 2"
					vector-effect="non-scaling-stroke"
				/>
				<circle
					cx={hoveredPoint.x}
					cy={hoveredPoint.y}
					r="3.5"
					fill={strokeVar}
					stroke="var(--surface-raised)"
					stroke-width="1.5"
					vector-effect="non-scaling-stroke"
				/>
			{:else if coords.length > 0}
				{@const last = coords[coords.length - 1]}
				<circle cx={last.x} cy={last.y} r="3" fill={strokeVar} vector-effect="non-scaling-stroke" />
			{/if}
		</svg>
	</div>

	{#if points.length > 1 && !compact}
		<div
			class="text-muted-foreground mt-1 flex items-center justify-between font-mono text-[10px] tabular-nums"
		>
			<span>{points[0].label}</span>
			<span>{points[Math.floor(points.length / 2)].label}</span>
			<span>{points[points.length - 1].label}</span>
		</div>
	{/if}
</div>
