<template>
    <div class="flex flex-col bg-slate-700 p-4 rounded rounded-lg gap-2 shadow-xl">
        <h1 class="text-lg uppercase">Minecraft</h1>
        <p class="text-gray-500">
            Link your Microsoft account to get on the BUK Minecraft whitelist, for both Java and Bedrock.
        </p>
        <p v-if="message" :class="messageOk ? 'text-green-400' : 'text-red-400'">{{ message }}</p>
        <div class="flex flex-col gap-2">
            <div v-for="mc in settings.minecraft ?? []" :key="mc.xuid" class="flex bg-slate-800 p-2 rounded rounded-lg px-4">
                <div class="my-auto">
                    <h1 class="text-lg">{{ mc.javaName || mc.gamertag }}</h1>
                    <p class="text-gray-400 text-sm" v-if="mc.javaUuid">Java: {{ mc.javaName }}</p>
                    <p class="text-gray-400 text-sm" v-else>Java: no Java profile on this account</p>
                    <p class="text-gray-400 text-sm">Bedrock: {{ mc.gamertag }}</p>
                </div>
                <XMarkIcon
                    class="h-10 w-10 ml-auto my-auto fill-red-500 hover:fill-red-600 hover:-translate-y-0.5 transition duration-100 cursor-pointer"
                    @click="remove(mc.xuid)"
                ></XMarkIcon>
            </div>
        </div>
        <button
            @click="login"
            :disabled="busy || !configured"
            class="mt-2 bg-green-500 p-2 rounded rounded-lg px-3 hover:bg-green-600 transition duration-100 hover:-translate-y-0.5 uppercase disabled:opacity-50"
            v-if="(settings.minecraft?.length ?? 0) < 2"
        >
            {{ busy ? "Linking..." : "Link Microsoft account" }}
        </button>
        <p class="text-gray-500" v-if="!configured">Microsoft login is not set up yet.</p>
        <p class="text-gray-500" v-if="(settings.minecraft?.length ?? 0) >= 2">You can link at most 2 Microsoft accounts</p>
    </div>
    <div class="px-4 mt-2">
        <p class="text-gray-500">
            Java players join with their usual name. Bedrock players join through the BUK server and show up with a
            "." in front of their gamertag.
        </p>
    </div>
</template>
<script lang="ts" setup>
import { Settings } from "@/services/api/types";
import { completeLogin, login as msLogin, microsoftConfigured, unlink } from "@/services/minecraft";
import { XMarkIcon } from "@heroicons/vue/24/solid";
import { ref } from "vue";

defineProps<{
    settings: Settings;
}>();

const configured = microsoftConfigured();
const busy = ref(false);
const message = ref("");
const messageOk = ref(true);

const javaNotes: { [k: string]: string } = {
    no_profile: "No Java profile was found on this account, so only Bedrock is whitelisted. If you own Java, start the Minecraft launcher once and link again.",
    minecraft_api_forbidden: "Java could not be checked right now, so only Bedrock is whitelisted. Try again later.",
    minecraft_api_unavailable: "Java could not be checked right now, so only Bedrock is whitelisted. Try again later.",
};

const login = async () => {
    busy.value = true;
    await msLogin();
};

const remove = async (xuid: string) => {
    const r = await unlink(xuid);
    if (!r.ok) {
        messageOk.value = false;
        message.value = r.error.message;
    }
};

busy.value = true;
completeLogin()
    .then((r) => {
        if (!r) return;
        messageOk.value = r.ok;
        message.value = r.ok
            ? r.javaUnavailable
                ? javaNotes[r.javaUnavailable] ?? "Linked."
                : "Linked. You are whitelisted for Java and Bedrock."
            : r.message;
    })
    .catch(() => {
        messageOk.value = false;
        message.value = "Something went wrong, please try again";
    })
    .finally(() => (busy.value = false));
</script>
