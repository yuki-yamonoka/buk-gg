export type DiscordUser = {
    id: string
    username: string
    discriminator: string
}

export type MinecraftLink = {
    xuid: string
    gamertag: string
    floodgateUuid: string
    floodgateName: string
    javaUuid?: string
    javaName?: string
    linkedAt: string
    updatedAt: string
}

export type Settings = {
    discords: DiscordUser[]
    minecraft?: MinecraftLink[]
}

export type ApiError = {
    error: string
    message: string
}

export type ApiResult<T> = { ok: true, data: T } | { ok: false, error: ApiError }

export type LinkResponse = {
    settings: Settings
    link: MinecraftLink
    javaUnavailable?: string
}

export type User = {
    id: string
    isAdmin: boolean
}

export type Config = {
    adminIds: string[]
    guildIds: string[]
    memberRoleId: string
}

export type Guild = {
    id: string
    name: string
    icon: string
}