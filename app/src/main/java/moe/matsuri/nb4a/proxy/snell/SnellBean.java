package moe.matsuri.nb4a.proxy.snell;

import androidx.annotation.NonNull;

import com.esotericsoftware.kryo.io.ByteBufferInput;
import com.esotericsoftware.kryo.io.ByteBufferOutput;

import org.jetbrains.annotations.NotNull;

import io.nekohasekai.sagernet.fmt.AbstractBean;
import io.nekohasekai.sagernet.fmt.KryoConverters;

public class SnellBean extends AbstractBean {

    public static final Creator<SnellBean> CREATOR = new CREATOR<SnellBean>() {
        @NonNull
        @Override
        public SnellBean newInstance() {
            return new SnellBean();
        }

        @Override
        public SnellBean[] newArray(int size) {
            return new SnellBean[size];
        }
    };

    public String psk;
    public String userKey;
    public Integer version; // 4, 5, 6
    public Boolean reuse;
    public String obfsMode; // "", "http", "tls" (for v4/v5)
    public String obfsHost;
    public String mode; // "default", "unshaped", "unsafe-raw" (for v6)

    @Override
    public void initializeDefaultValues() {
        super.initializeDefaultValues();
        if (serverPort == null || serverPort <= 0) serverPort = 443;
        if (psk == null) psk = "";
        if (userKey == null) userKey = "";
        if (version == null || version <= 0) version = 6;
        if (reuse == null) reuse = true;
        if (obfsMode == null) obfsMode = "";
        if (obfsHost == null) obfsHost = "";
        if (mode == null || mode.isEmpty()) mode = "default";
    }

    @Override
    public void serialize(ByteBufferOutput output) {
        output.writeInt(0);
        super.serialize(output);
        output.writeString(psk);
        output.writeString(userKey);
        output.writeInt(version != null ? version : 6);
        output.writeBoolean(reuse == null || reuse);
        output.writeString(obfsMode);
        output.writeString(obfsHost);
        output.writeString(mode);
    }

    @Override
    public void deserialize(ByteBufferInput input) {
        int ver = input.readInt();
        super.deserialize(input);
        psk = input.readString();
        userKey = input.readString();
        version = input.readInt();
        reuse = input.readBoolean();
        obfsMode = input.readString();
        obfsHost = input.readString();
        mode = input.readString();
    }

    @NotNull
    @Override
    public SnellBean clone() {
        return KryoConverters.deserialize(new SnellBean(), KryoConverters.serialize(this));
    }
}
