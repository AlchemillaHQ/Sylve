<script lang="ts">
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';

	interface Props {
		id?: string;
		label: string;
		checked: boolean;
		classes?: string;
		disabled?: boolean;
		title?: string;
	}

	let {
		id = '',
		label = '',
		checked = $bindable(false),
		classes = 'flex items-center gap-2',
		disabled = false,
		title = ''
	}: Props = $props();

	const uid = $props.id();
	let checkboxId = $derived(id || uid);
</script>

{#if title}
	<Tooltip.Root>
		<div class={classes}>
			<Checkbox id={checkboxId} bind:checked aria-labelledby="{checkboxId}-label" {disabled} />
			<Tooltip.Trigger>
				{#snippet child({ props })}
					<Label
						{...props}
						id="{checkboxId}-label"
						for={checkboxId}
						class="text-sm font-medium leading-snug peer-disabled:cursor-not-allowed peer-disabled:opacity-70"
					>
						{label}
					</Label>
				{/snippet}
			</Tooltip.Trigger>
		</div>
		<Tooltip.Content side="top" sideOffset={2} class="max-w-xs whitespace-normal">
			<p class="text-justify leading-relaxed [text-align-last:justify]">{title}</p>
		</Tooltip.Content>
	</Tooltip.Root>
{:else}
	<div class={classes}>
		<Checkbox id={checkboxId} bind:checked aria-labelledby="{checkboxId}-label" {disabled} />
		<Label
			id="{checkboxId}-label"
			for={checkboxId}
			class="text-sm font-medium leading-snug peer-disabled:cursor-not-allowed peer-disabled:opacity-70"
		>
			{label}
		</Label>
	</div>
{/if}
