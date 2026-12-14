<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { typeOf, type TransportType } from './notifications';

	let { type, class: className = 'size-4' }: { type: TransportType; class?: string } = $props();

	let info = $derived(typeOf(type));
</script>

<span class="{info.icon} {info.color} shrink-0 {className}" aria-hidden="true"></span>
