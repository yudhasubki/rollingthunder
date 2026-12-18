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
		class="text-foreground inline-flex items-baseline font-extrabold tracking-[-0.03em] {size ===
		'lg'
			? 'text-[22px]'
			: size === 'md'
				? 'text-[16px]'
				: 'text-[13.5px]'}"
	>
		<span>{APPLICATION.name}</span>
	</span>
	{#if showTagline}
		<span class="text-muted-foreground mt-0.5 text-[11.5px] font-medium">
			Multi-engine database studio
		</span>
	{/if}
</span>
