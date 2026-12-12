package moe.matsuri.nb4a.proxy.masque;

import androidx.annotation.NonNull;

import com.esotericsoftware.kryo.io.ByteBufferInput;
import com.esotericsoftware.kryo.io.ByteBufferOutput;

import org.jetbrains.annotations.NotNull;

import io.nekohasekai.sagernet.fmt.AbstractBean;
import io.nekohasekai.sagernet.fmt.KryoConverters;

public class MasqueBean extends AbstractBean {

    public static final Creator<MasqueBean> CREATOR = new CREATOR<MasqueBean>() {
        @NonNull
        @Override
        public MasqueBean newInstance() {
            return new MasqueBean();
        }

        @Override
        public MasqueBean[] newArray(int size) {
            return new MasqueBean[size];
        }
    };

    public String privateKey;
    public String publicKey;
    public String ip;
    public String ipv6;
    public String uri;
    public String sni;
    public Integer mtu;
    public Boolean udp;
    public Boolean remoteDnsResolve;
    public String dns; // comma/newline separated DNS servers, e.g. "1.1.1.1,8.8.8.8"
    public String congestionController;

    @Override
    public void initializeDefaultValues() {
        super.initializeDefaultValues();
        if (serverPort == null || serverPort <= 0) serverPort = 443;
        if (privateKey == null) privateKey = "";
        if (publicKey == null) publicKey = "";
        if (ip == null || ip.isEmpty()) ip = "172.16.0.2";
        if (ipv6 == null) ipv6 = "";
        if (uri == null || uri.isEmpty()) uri = "https://cloudflareaccess.com";
        if (sni == null || sni.isEmpty()) sni = "www.cloudflareaccess.com";
        if (mtu == null || mtu <= 0) mtu = 1280;
        if (udp == null) udp = true;
        if (remoteDnsResolve == null) remoteDnsResolve = true;
        if (dns == null || dns.isEmpty()) dns = "1.1.1.1,8.8.8.8";
        if (congestionController == null || congestionController.isEmpty()) congestionController = "bbr";
    }

    @Override
    public void serialize(ByteBufferOutput output) {
        output.writeInt(0);
        super.serialize(output);
        output.writeString(privateKey);
        output.writeString(publicKey);
        output.writeString(ip);
        output.writeString(ipv6);
        output.writeString(uri);
        output.writeString(sni);
        output.writeInt(mtu != null ? mtu : 1280);
        output.writeBoolean(udp == null || udp);
        output.writeBoolean(remoteDnsResolve == null || remoteDnsResolve);
        output.writeString(dns);
        output.writeString(congestionController);
    }

    @Override
    public void deserialize(ByteBufferInput input) {
        int version = input.readInt();
        super.deserialize(input);
        privateKey = input.readString();
        publicKey = input.readString();
        ip = input.readString();
        ipv6 = input.readString();
        uri = input.readString();
        sni = input.readString();
        mtu = input.readInt();
        udp = input.readBoolean();
        remoteDnsResolve = input.readBoolean();
        dns = input.readString();
        congestionController = input.readString();
    }

    @NotNull
    @Override
    public MasqueBean clone() {
        return KryoConverters.deserialize(new MasqueBean(), KryoConverters.serialize(this));
    }
}
