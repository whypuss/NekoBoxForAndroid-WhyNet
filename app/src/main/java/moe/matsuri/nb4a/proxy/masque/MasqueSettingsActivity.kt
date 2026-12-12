package moe.matsuri.nb4a.proxy.masque

import android.os.Bundle
import androidx.preference.EditTextPreference
import androidx.preference.PreferenceFragmentCompat
import io.nekohasekai.sagernet.Key
import io.nekohasekai.sagernet.R
import io.nekohasekai.sagernet.database.preference.EditTextPreferenceModifiers
import io.nekohasekai.sagernet.ktx.applyDefaultValues
import io.nekohasekai.sagernet.ui.profile.ProfileSettingsActivity
import moe.matsuri.nb4a.proxy.PreferenceBinding
import moe.matsuri.nb4a.proxy.PreferenceBindingManager
import moe.matsuri.nb4a.proxy.Type

class MasqueSettingsActivity : ProfileSettingsActivity<MasqueBean>() {
    override fun createEntity() = MasqueBean().applyDefaultValues()

    private val pbm = PreferenceBindingManager()
    private val name = pbm.add(PreferenceBinding(Type.Text, "name"))
    private val serverAddress = pbm.add(PreferenceBinding(Type.Text, "serverAddress"))
    private val serverPort = pbm.add(PreferenceBinding(Type.TextToInt, "serverPort"))
    private val privateKey = pbm.add(PreferenceBinding(Type.Text, "privateKey"))
    private val publicKey = pbm.add(PreferenceBinding(Type.Text, "publicKey"))
    private val ip = pbm.add(PreferenceBinding(Type.Text, "ip"))
    private val ipv6 = pbm.add(PreferenceBinding(Type.Text, "ipv6"))
    private val uri = pbm.add(PreferenceBinding(Type.Text, "uri"))
    private val sni = pbm.add(PreferenceBinding(Type.Text, "sni"))
    private val mtu = pbm.add(PreferenceBinding(Type.TextToInt, "mtu"))
    private val udp = pbm.add(PreferenceBinding(Type.Bool, "udp"))
    private val remoteDnsResolve = pbm.add(PreferenceBinding(Type.Bool, "remoteDnsResolve"))
    private val dns = pbm.add(PreferenceBinding(Type.Text, "dns"))
    private val congestionController = pbm.add(PreferenceBinding(Type.Text, "congestionController"))

    override fun MasqueBean.init() {
        pbm.writeToCacheAll(this)
    }

    override fun MasqueBean.serialize() {
        pbm.fromCacheAll(this)
    }

    override fun PreferenceFragmentCompat.createPreferences(
        savedInstanceState: Bundle?,
        rootKey: String?
    ) {
        addPreferencesFromResource(R.xml.masque_preferences)

        findPreference<EditTextPreference>(Key.SERVER_PORT)!!.apply {
            setOnBindEditTextListener(EditTextPreferenceModifiers.Port)
        }
        findPreference<EditTextPreference>("mtu")!!.apply {
            setOnBindEditTextListener(EditTextPreferenceModifiers.Number)
        }
        findPreference<EditTextPreference>("privateKey")!!.apply {
            summaryProvider = PasswordSummaryProvider
        }
    }
}
