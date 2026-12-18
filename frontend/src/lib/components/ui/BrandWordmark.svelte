<script lang="ts">
	import { APPLICATION } from '$lib/config/application';

	interface Props {
		size?: 'sm' | 'md' | 'lg';
		showTagline?: boolean;
		class?: string;
	}

	let { size = 'sm', showTagline = false, class: className = '' }: Props = $props();
</script>

<span class="inline-flex flex-col select-none {className}">
	<span
		class="text-foreground inline-flex items-baseline gap-1.5 font-extrabold tracking-[-0.03em] {size ===
		'lg'
			? 'text-[22px]'
			: size === 'md'
				? 'text-[16px]'
				: 'text-[13.5px]'}"
	>
		<span>{APPLICATION.name}</span>
		<span
			class="bg-primary inline-block rounded-full {size === 'lg'
				? 'h-2 w-2'
				: size === 'md'
					? 'h-1.5 w-1.5'
					: 'h-1.5 w-1.5'}"
			aria-hidden="true"
		></span>
	</span>
	{#if showTagline}
		<span class="text-muted-foreground mt-0.5 text-[11.5px] font-medium">
			Multi-engine database studio
		</span>
	{/if}
</span>
