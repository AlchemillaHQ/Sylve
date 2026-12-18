<script lang="ts">
	import SimpleSelect from '$lib/components/custom/SimpleSelect.svelte';
	import CustomValueInput from '$lib/components/ui/custom-input/value.svelte';
	import {
		UNIT_LABEL,
		units,
		type Duration,
		type Unit
	} from '$lib/components/zen/Services/Guard/guard';

	interface Props {
		label: string;
		value: Duration;
		hint?: string;
		disabled?: boolean;
		classes?: string;
	}

	let { label, value = $bindable(), hint = '', disabled = false, classes = '' }: Props = $props();

	const unitOptions = $derived(
		units(value.unit).map((unit) => ({ value: unit, label: UNIT_LABEL[unit] }))
	);
</script>

<div class="grid grid-cols-[1fr_8rem] items-start gap-2 {classes}">
	<CustomValueInput
		{label}
		placeholder="10"
		{hint}
		{disabled}
		bind:value={value.amount}
		classes="space-y-1.5"
	/>
	<SimpleSelect
		label="Unit"
		options={unitOptions}
		{disabled}
		classes={{
			parent: 'min-w-0 space-y-1.5',
			label: 'flex h-7 items-center whitespace-nowrap text-sm',
			trigger: 'inline-flex h-9 w-full min-w-0 items-center overflow-hidden px-3 py-1 text-left'
		}}
		bind:value={value.unit}
		onChange={(unit) => (value.unit = unit as Unit)}
	/>
</div>
