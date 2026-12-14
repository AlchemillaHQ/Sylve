<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { Button } from '$lib/components/ui/button/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import Picker from '../../Datacenter/Permissions/Picker.svelte';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import Toggle from '../../VMs/Create/Toggle.svelte';
	import { OS_OPTIONS, type Draft, type Field } from '../Create/create';
	import Segmented from './Segmented.svelte';

	let {
		id,
		draft = $bindable(),
		images,
		disabled = false,
		problem,
		touch
	}: {
		id: string;
		draft: Draft;
		images: string[];
		disabled?: boolean;
		problem: (field: Field) => string;
		touch: (field: Field) => void;
	} = $props();

	let asText = $state(false);
	let text = $state('');

	const secret = (name: string) => /pass|secret|key|token/i.test(name);

	function parse(value: string) {
		text = value;
		draft.env = value
			.split('\n')
			.filter((line) => line.trim())
			.map((line) => {
				const index = line.indexOf('=');
				return index < 0
					? { name: line.trim(), value: '' }
					: { name: line.slice(0, index).trim(), value: line.slice(index + 1) };
			});
	}

	function toggleText() {
		if (!asText) {
			text = draft.env
				.filter((entry) => entry.name.trim())
				.map((entry) => `${entry.name}=${entry.value}`)
				.join('\n');
		}
		asText = !asText;
	}
</script>

<FieldBlock
	id="{id}-image"
	label="Image"
	help="The image to run, as a registry path and tag, for example ghcr.io/daemonless/redis:latest. Pick one already on the pool, or type any image to pull it."
	error={problem('image')}
>
	<Picker
		id="{id}-image"
		value={draft.image}
		options={images.map((image) => ({ value: image, label: image }))}
		placeholder="Choose or Type an Image"
		search="Search or type an image…"
		empty="No images on this pool yet. Type one to pull it."
		custom={(typed) => (/\s/.test(typed) ? '' : typed)}
		exact
		{disabled}
		invalid={Boolean(problem('image'))}
		onChange={(value) => {
			draft.image = value;
			touch('image');
		}}
	/>
</FieldBlock>
<FieldBlock
	id="{id}-os"
	label="Image OS"
	help="Auto runs the FreeBSD build of an image when it has one, and otherwise the Linux build, through FreeBSD’s Linux compatibility."
	labelFor={false}
>
	<Segmented
		label="Image OS"
		options={OS_OPTIONS}
		value={draft.os}
		{disabled}
		onChange={(value) => (draft.os = value as Draft['os'])}
	/>
</FieldBlock>
<Toggle
	id="{id}-pull"
	label="Always Pull the Image"
	help="Download the image again even when the pool already has it, to get the newest build of its tag."
	checked={draft.pullImage}
	{disabled}
	onChange={(value) => (draft.pullImage = value)}
/>
<FieldBlock
	id="{id}-env"
	label="Environment"
	help="Variables set inside the container. Values of names with pass, secret, key or token in them are hidden until you focus them."
	error={problem('env')}
	labelFor={false}
>
	{#snippet extra()}
		<Button
			type="button"
			variant="outline"
			size="sm"
			class="h-7 gap-1.5 text-xs"
			{disabled}
			onclick={toggleText}
		>
			<span
				class="{asText ? 'icon-[lucide--list]' : 'icon-[lucide--file-text]'} size-3.5"
				aria-hidden="true"
			></span>
			{asText ? 'Edit as List' : 'Edit as Text'}
		</Button>
	{/snippet}
	{#if asText}
		<Textarea
			id="{id}-env-text"
			value={text}
			placeholder="NAME=value"
			rows={6}
			class="font-mono text-xs placeholder:font-sans"
			{disabled}
			aria-label="Environment, one NAME=value per line"
			oninput={(event) => parse(event.currentTarget.value)}
			onblur={() => touch('env')}
		/>
	{:else}
		<div class="space-y-2">
			{#each draft.env as entry, index (index)}
				<div class="flex items-center gap-2">
					<Input
						id="{id}-env-{index}-name"
						value={entry.name}
						placeholder="Name"
						autocomplete="off"
						spellcheck={false}
						class="w-2/5 font-mono placeholder:font-sans"
						{disabled}
						aria-label="Variable {index + 1} name"
						oninput={(event) => (draft.env[index].name = event.currentTarget.value)}
						onblur={() => touch('env')}
					/>
					<Input
						id="{id}-env-{index}-value"
						value={entry.value}
						placeholder="Value"
						type={secret(entry.name) ? 'password' : 'text'}
						showPasswordOnFocus
						autocomplete={secret(entry.name) ? 'new-password' : 'off'}
						spellcheck={false}
						class="min-w-0 flex-1 font-mono placeholder:font-sans"
						{disabled}
						aria-label="Variable {index + 1} value"
						oninput={(event) => (draft.env[index].value = event.currentTarget.value)}
					/>
					<Button
						type="button"
						variant="outline"
						size="icon"
						class="size-9 shrink-0"
						{disabled}
						aria-label="Remove variable {entry.name || index + 1}"
						onclick={() => draft.env.splice(index, 1)}
					>
						<span class="icon-[lucide--trash-2] size-4" aria-hidden="true"></span>
					</Button>
				</div>
			{:else}
				<p
					class="text-muted-foreground rounded-md border border-dashed px-3 py-4 text-center text-sm"
				>
					No variables. The image’s own defaults apply.
				</p>
			{/each}
			<Button
				type="button"
				variant="outline"
				size="sm"
				class="h-8 gap-1.5"
				{disabled}
				onclick={() => draft.env.push({ name: '', value: '' })}
			>
				<span class="icon-[lucide--plus] size-4" aria-hidden="true"></span>Add Variable
			</Button>
		</div>
	{/if}
</FieldBlock>
