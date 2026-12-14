<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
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
	label="Pull the Newest Build"
	help="Download the image again even when the pool already has it, to get the newest build of its tag."
	checked={draft.pullImage}
	{disabled}
	onChange={(value) => (draft.pullImage = value)}
/>
