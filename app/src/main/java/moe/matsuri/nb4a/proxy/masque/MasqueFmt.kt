package moe.matsuri.nb4a.proxy.masque

import io.nekohasekai.sagernet.ktx.blankAsNull
import io.nekohasekai.sagernet.ktx.linkBuilder
import io.nekohasekai.sagernet.ktx.toLink
import io.nekohasekai.sagernet.ktx.urlSafe
import moe.matsuri.nb4a.SingBoxOptions
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull

fun buildSingBoxOutboundMasqueBean(bean: MasqueBean): SingBoxOptions.Outbound_MasqueOptions {
    return SingBoxOptions.Outbound_MasqueOptions().apply {
        type = "masque"
        server = bean.serverAddress
        server_port = bean.serverPort
        private_key = bean.privateKey.blankAsNull()
        public_key = bean.publicKey.blankAsNull()
        ip = bean.ip.blankAsNull() ?: "172.16.0.2"
        ipv6 = bean.ipv6.blankAsNull()
        uri = bean.uri.blankAsNull() ?: "https://cloudflareaccess.com"
        sni = bean.sni.blankAsNull() ?: "www.cloudflareaccess.com"
        mtu = (bean.mtu ?: 1280).takeIf { it in 576..1500 } ?: 1280
        udp = bean.udp != false
        remote_dns_resolve = bean.remoteDnsResolve != false
        congestion_controller = bean.congestionController.blankAsNull() ?: "bbr"
        val dnsList = (bean.dns ?: "")
            .split(",", "\n", " ")
            .map { it.trim() }
            .filter { it.isNotEmpty() }
        if (dnsList.isNotEmpty()) {
            dns = dnsList
        }
    }
}

fun MasqueBean.toUri(): String {
    val builder = linkBuilder()
        .host(serverAddress)
        .port(serverPort)
    if (!name.isNullOrBlank()) {
        builder.encodedFragment(name.urlSafe())
    }
    if (!privateKey.isNullOrBlank()) builder.addQueryParameter("private-key", privateKey)
    if (!publicKey.isNullOrBlank()) builder.addQueryParameter("public-key", publicKey)
    if (!ip.isNullOrBlank()) builder.addQueryParameter("ip", ip)
    if (!ipv6.isNullOrBlank()) builder.addQueryParameter("ipv6", ipv6)
    if (!uri.isNullOrBlank()) builder.addQueryParameter("uri", uri)
    if (!sni.isNullOrBlank()) builder.addQueryParameter("sni", sni)
    if ((mtu ?: 1280) > 0) builder.addQueryParameter("mtu", (mtu ?: 1280).toString())
    if (udp == false) builder.addQueryParameter("udp", "0")
    if (remoteDnsResolve == false) builder.addQueryParameter("remote-dns-resolve", "0")
    if (!dns.isNullOrBlank()) builder.addQueryParameter("dns", dns)
    if (!congestionController.isNullOrBlank()) {
        builder.addQueryParameter("congestion-controller", congestionController)
    }
    return builder.toLink("masque")
}

fun parseMasque(url: String): MasqueBean {
    val trimmed = url.trim()
    val link = trimmed.replaceFirst("masque://", "https://").toHttpUrlOrNull()
        ?: error("invalid masque link $url")
    return MasqueBean().apply {
        serverAddress = link.host
        serverPort = link.port
        name = link.fragment ?: ""
        privateKey = link.queryParameter("private-key")
            ?: link.queryParameter("private_key")
            ?: link.username
            ?: ""
        publicKey = link.queryParameter("public-key")
            ?: link.queryParameter("public_key")
            ?: ""
        ip = link.queryParameter("ip") ?: "172.16.0.2"
        ipv6 = link.queryParameter("ipv6") ?: ""
        uri = link.queryParameter("uri") ?: "https://cloudflareaccess.com"
        sni = link.queryParameter("sni") ?: "www.cloudflareaccess.com"
        mtu = link.queryParameter("mtu")?.toIntOrNull()?.takeIf { it in 576..1500 } ?: 1280
        val udpParam = link.queryParameter("udp")
        udp = udpParam == null || udpParam == "1" || udpParam.equals("true", ignoreCase = true)
        val rdrParam = link.queryParameter("remote-dns-resolve")
            ?: link.queryParameter("remote_dns_resolve")
        remoteDnsResolve = rdrParam == null || rdrParam == "1" || rdrParam.equals("true", ignoreCase = true)
        dns = link.queryParameter("dns") ?: "1.1.1.1,8.8.8.8"
        congestionController = link.queryParameter("congestion-controller")
            ?: link.queryParameter("congestion_controller")
            ?: "bbr"
    }
}
