package moe.matsuri.nb4a.proxy.snell

import io.nekohasekai.sagernet.ktx.blankAsNull
import io.nekohasekai.sagernet.ktx.decodeBase64UrlSafe
import io.nekohasekai.sagernet.ktx.linkBuilder
import io.nekohasekai.sagernet.ktx.toLink
import io.nekohasekai.sagernet.ktx.urlSafe
import moe.matsuri.nb4a.SingBoxOptions
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull

fun buildSingBoxOutboundSnellBean(bean: SnellBean): SingBoxOptions.Outbound_SnellOptions {
    return SingBoxOptions.Outbound_SnellOptions().apply {
        type = "snell"
        server = bean.serverAddress
        server_port = bean.serverPort
        psk = bean.psk.blankAsNull()
        user_key = bean.userKey.blankAsNull()
        version = (bean.version ?: 6).takeIf { it in 4..6 } ?: 6
        reuse = bean.reuse != false
        obfs_mode = bean.obfsMode.blankAsNull()
        obfs_host = bean.obfsHost.blankAsNull()
        mode = bean.mode.blankAsNull() ?: "default"
    }
}

fun SnellBean.toUri(): String {
    val builder = linkBuilder()
        .host(serverAddress)
        .port(serverPort)
    if (!psk.isNullOrBlank()) {
        builder.username(psk)
    }
    if (!name.isNullOrBlank()) {
        builder.encodedFragment(name.urlSafe())
    }
    builder.addQueryParameter("version", (version ?: 6).toString())
    if (reuse == false) {
        builder.addQueryParameter("reuse", "false")
    } else {
        builder.addQueryParameter("reuse", "true")
    }
    if (!mode.isNullOrBlank() && (version ?: 6) == 6) {
        builder.addQueryParameter("mode", mode)
    }
    if (!obfsMode.isNullOrBlank()) {
        builder.addQueryParameter("obfs", obfsMode)
        if (!obfsHost.isNullOrBlank()) {
            builder.addQueryParameter("obfs-host", obfsHost)
        }
    }
    if (!userKey.isNullOrBlank()) {
        builder.addQueryParameter("user-key", userKey)
    }
    return builder.toLink("snell")
}

fun parseSnell(url: String): SnellBean {
    val trimmed = url.trim()
    val body = trimmed.removePrefix("snell://")
    val fragment = body.substringAfter("#", "")
    val withoutFrag = body.substringBefore("#")
    val queryPart = withoutFrag.substringAfter("?", "")
    val mainPart = withoutFrag.substringBefore("?")

    // Support Shadowrocket/Surge base64 payload: snell://base64(cipher:psk@host:port)?version=6&...
    val normalizedUrl = if (!mainPart.contains("@") && !mainPart.contains(":")) {
        val decoded = runCatching { mainPart.decodeBase64UrlSafe() }.getOrNull().orEmpty()
        if (decoded.contains("@")) {
            val userInfo = decoded.substringBefore("@")
            val hostPort = decoded.substringAfter("@")
            val pskPart = if (userInfo.contains(":")) userInfo.substringAfter(":") else userInfo
            buildString {
                append("https://")
                append(pskPart.urlSafe())
                append("@")
                append(hostPort)
                if (queryPart.isNotEmpty()) append("?").append(queryPart)
                if (fragment.isNotEmpty()) append("#").append(fragment)
            }
        } else {
            trimmed.replaceFirst("snell://", "https://")
        }
    } else {
        trimmed.replaceFirst("snell://", "https://")
    }

    val link = normalizedUrl.toHttpUrlOrNull() ?: error("invalid snell link $url")
    return SnellBean().apply {
        serverAddress = link.host
        serverPort = link.port
        name = link.fragment ?: ""
        psk = link.queryParameter("psk")
            ?: link.username.ifBlank { link.password }
        userKey = link.queryParameter("user-key")
            ?: link.queryParameter("user_key")
            ?: ""
        version = link.queryParameter("version")?.toIntOrNull()?.takeIf { it in 4..6 } ?: 6
        val reuseParam = link.queryParameter("reuse")
        reuse = reuseParam == null || reuseParam == "1" || reuseParam.equals("true", ignoreCase = true)
        obfsMode = link.queryParameter("obfs") ?: link.queryParameter("obfs-mode") ?: ""
        obfsHost = link.queryParameter("obfs-host") ?: link.queryParameter("obfs_host") ?: ""
        mode = link.queryParameter("mode") ?: "default"
        initializeDefaultValues()
    }
}
