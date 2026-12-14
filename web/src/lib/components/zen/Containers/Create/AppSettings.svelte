<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { Input } from '$lib/components/ui/input/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import type { CatalogTemplate, CatalogVariable } from '$lib/types/container/catalog';
	import type { UsedPort } from '$lib/types/container/container';
	import { nextFreePort, portConflict } from '$lib/utils/container/ports';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import AppIcon from './AppIcon.svelte';
	import { askedVariables, generated, stackMembers, type Settings } from './catalog';

	let {
		id,
		hostname,
		template,
		settings = $bindable(),
		datasets,
		usedPorts,
		disabled = false,
		problem,
		touch
	}: {
		id: string;
		hostname: string;
		template: CatalogTemplate;
		settings: Settings;
		datasets: string[];
		usedPorts: UsedPort[];
		disabled?: boolean;
		problem: (name: string) => string;
		touch: (name: string) => void;
	} = $props();

	let advanced = $state(false);
	let asked = $derived(askedVariables(template, settings));
	let members = $derived(stackMembers(template, settings));
	let basic = $derived(template.variables.filter((variable) => !variable.advanced));
	let extra = $derived(template.variables.filter((variable) => variable.advanced));
	let open = $derived(advanced || extra.some((variable) => Boolean(problem(variable.name))));

	function help(variable: CatalogVariable): string {
		return [
			variable.hint,
			variable.target
				? `Mounted at ${variable.target} in the container. Pick a ZFS dataset or type a host directory${variable.optional ? '' : ', or leave it empty for a new volume'}.`
				: '',
			variable.folders.length
				? `Holds ${variable.folders.join(', ')}. Leave it empty for a ZFS dataset per folder under the stack. A directory or dataset you give must already contain them.`
				: '',
			variable.placeholder ? `For example ${variable.placeholder}.` : '',
			generated(variable) ? 'Leave it empty to have one generated.' : ''
		]
			.filter(Boolean)
			.join(' ');
	}

	function placeholder(variable: CatalogVariable): string {
		if (variable.target) return variable.optional ? 'Not Mounted' : 'New Volume';
		if (variable.folders.length) return 'New Datasets';
		if (generated(variable)) return 'Generated';
		if (variable.optional) return 'Optional';
		return variable.label || variable.name;
	}

	function otherPorts(variable: CatalogVariable): number[] {
		return [...template.variables, ...asked]
			.filter(
				(other) =>
					other.type === 'port' &&
					other.name !== variable.name &&
					(other.protocol || 'tcp') === (variable.protocol || 'tcp')
			)
			.map((other) => Number(settings.values[other.name]));
	}
</script>

{#snippet field(variable: CatalogVariable)}
	{@const fieldId = `${id}-var-${variable.name}`}
	{@const options = Object.entries(variable.values)}
	<FieldBlock
		id={fieldId}
		label={variable.label || variable.name}
		help={help(variable)}
		error={problem(variable.name)}
		labelFor={!options.length}
	>
		{#if options.length}
			<Select.Root
				type="single"
				value={settings.values[variable.name] ?? ''}
				onValueChange={(value) => (settings.values[variable.name] = value)}
				{disabled}
			>
				<Select.Trigger
					id={fieldId}
					class="bg-background h-9 w-full dark:hover:bg-input/30"
					aria-labelledby="{fieldId}-heading"
				>
					<span class="truncate">
						{variable.values[settings.values[variable.name] ?? ''] ?? placeholder(variable)}
					</span>
				</Select.Trigger>
				<Select.Content class="z-60">
					{#each options as [value, label] (value)}
						<Select.Item {value} {label}>{label}</Select.Item>
					{/each}
				</Select.Content>
			</Select.Root>
		{:else}
			<Input
				id={fieldId}
				value={settings.values[variable.name] ?? ''}
				placeholder={placeholder(variable)}
				type={variable.type === 'secret' ? 'password' : 'text'}
				showPasswordOnFocus={variable.type === 'secret'}
				inputmode={variable.type === 'port' ? 'numeric' : undefined}
				list={variable.target ? `${id}-datasets` : undefined}
				autocomplete={variable.type === 'secret' ? 'new-password' : 'off'}
				spellcheck={false}
				class={variable.target || variable.type === 'port' ? 'font-mono placeholder:font-sans' : ''}
				{disabled}
				oninput={(event) => (settings.values[variable.name] = event.currentTarget.value)}
				onblur={() => touch(variable.name)}
				aria-invalid={problem(variable.name) ? true : undefined}
			/>
		{/if}
		{#if variable.type === 'port'}
			{@const protocol = variable.protocol || 'tcp'}
			{@const port = Number(settings.values[variable.name])}
			{@const clash = port ? portConflict(usedPorts, protocol, port) : ''}
			{#if clash}
				{@const free = nextFreePort(usedPorts, protocol, port, otherPorts(variable))}
				<p class="flex items-start gap-1.5 text-xs text-amber-600 dark:text-amber-400">
					<span class="icon-[lucide--triangle-alert] mt-px size-3.5 shrink-0" aria-hidden="true"
					></span>
					<span>
						{clash}
						<button
							type="button"
							class="font-medium underline underline-offset-2"
							{disabled}
							onclick={() => (settings.values[variable.name] = String(free))}
						>
							Use {free}
						</button>
					</span>
				</p>
			{/if}
		{/if}
	</FieldBlock>
{/snippet}

<div class="flex items-start gap-3">
	<AppIcon
		source={template.app.source}
		app={template.app.id}
		name={template.app.name}
		{hostname}
		size="size-12"
	/>
	<div class="grid min-w-0 gap-1">
		<p class="font-medium">{template.app.name}</p>
		<p class="text-muted-foreground text-sm text-pretty">{template.app.description}</p>
	</div>
</div>

{#if template.app.os === 'linux' || members.length > 1}
	<div class="text-muted-foreground space-y-1.5 rounded-md border px-3 py-2.5 text-sm">
		{#if template.app.os === 'linux'}
			<p class="flex items-start gap-2">
				<span class="icon-[lucide--info] mt-0.5 size-4 shrink-0" aria-hidden="true"></span>
				A Linux app. It runs through FreeBSD’s Linux compatibility; most apps work well, a few may not.
			</p>
		{/if}
		{#if members.length > 1}
			<p class="flex items-start gap-2">
				<span class="icon-[lucide--layers] mt-0.5 size-4 shrink-0" aria-hidden="true"></span>
				<span>
					Runs as {members.length} containers on a network of their own:
					<span class="text-foreground">{members.join(', ')}</span>.
				</span>
			</p>
		{/if}
	</div>
{/if}

<datalist id="{id}-datasets">
	{#each datasets as dataset (dataset)}
		<option value={dataset}></option>
	{/each}
</datalist>

<div class="grid gap-4 sm:grid-cols-2">
	{#if template.stack}
		<FieldBlock
			id="{id}-stack"
			label="Stack Name"
			help="Names the stack’s containers, network and folders. A new name installs another copy."
			error={problem('__stack')}
		>
			<Input
				id="{id}-stack"
				value={settings.stack}
				placeholder={template.stack}
				autocomplete="off"
				spellcheck={false}
				class="font-mono placeholder:font-sans"
				{disabled}
				oninput={(event) => (settings.stack = event.currentTarget.value)}
				onblur={() => touch('__stack')}
				aria-invalid={problem('__stack') ? true : undefined}
			/>
		</FieldBlock>
	{/if}
	{#if template.app.variants.length > 1}
		<FieldBlock id="{id}-variant" label="Variant" help="Which build of the app to run.">
			<Select.Root
				type="single"
				value={settings.variant}
				onValueChange={(value) => (settings.variant = value)}
				{disabled}
			>
				<Select.Trigger id="{id}-variant" class="bg-background h-9 w-full dark:hover:bg-input/30">
					<span class="truncate">
						{template.app.variants.find((variant) => variant.id === settings.variant)?.label ??
							'Default'}
					</span>
				</Select.Trigger>
				<Select.Content class="z-60">
					{#each template.app.variants as variant (variant.id)}
						<Select.Item value={variant.id} label={variant.label}>{variant.label}</Select.Item>
					{/each}
				</Select.Content>
			</Select.Root>
		</FieldBlock>
	{/if}
	{#each template.choices as choice (choice.id)}
		{@const option = choice.options.find((entry) => entry.id === settings.choices[choice.id])}
		<FieldBlock id="{id}-choice-{choice.id}" label={choice.label} help={option?.doc || choice.doc}>
			<Select.Root
				type="single"
				value={settings.choices[choice.id] ?? ''}
				onValueChange={(value) => (settings.choices[choice.id] = value)}
				{disabled}
			>
				<Select.Trigger
					id="{id}-choice-{choice.id}"
					class="bg-background h-9 w-full dark:hover:bg-input/30"
				>
					<span class="truncate">{option?.label ?? choice.label}</span>
				</Select.Trigger>
				<Select.Content class="z-60">
					{#each choice.options as entry (entry.id)}
						<Select.Item value={entry.id} label={entry.label}>{entry.label}</Select.Item>
					{/each}
				</Select.Content>
			</Select.Root>
		</FieldBlock>
	{/each}
	{#each basic as variable (variable.name)}
		{@render field(variable)}
	{/each}
	{#each asked as variable (variable.name)}
		{@render field(variable)}
	{/each}
</div>

{#if extra.length}
	<button
		type="button"
		class="text-muted-foreground hover:text-foreground focus-visible:ring-ring flex items-center gap-1 rounded-sm text-sm font-medium focus-visible:ring-2 focus-visible:outline-none"
		aria-expanded={open}
		onclick={() => (advanced = !open)}
	>
		<span
			class="icon-[lucide--chevron-right] size-4 transition-transform {open ? 'rotate-90' : ''}"
			aria-hidden="true"
		></span>
		Advanced Settings
	</button>
	{#if open}
		<div class="grid gap-4 sm:grid-cols-2">
			{#each extra as variable (variable.name)}
				{@render field(variable)}
			{/each}
		</div>
	{/if}
{/if}
