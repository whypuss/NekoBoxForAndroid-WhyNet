package moe.matsuri.nb4a.proxy.whynet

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

class WhyNetSettingsActivity : ProfileSettingsActivity<WhyNetBean>() {
    override fun createEntity() = WhyNetBean().applyDefaultValues()

    private val pbm = PreferenceBindingManager()
    private val name = pbm.add(PreferenceBinding(Type.Text, "name"))
    private val serverAddress = pbm.add(PreferenceBinding(Type.Text, "serverAddress"))
    private val serverPort = pbm.add(PreferenceBinding(Type.TextToInt, "serverPort"))
    private val udpPort = pbm.add(PreferenceBinding(Type.TextToInt, "udpPort"))
    private val token = pbm.add(PreferenceBinding(Type.Text, "token"))
    private val mode = pbm.add(PreferenceBinding(Type.Text, "mode"))
    private val sni = pbm.add(PreferenceBinding(Type.Text, "sni"))
    private val pinSHA256 = pbm.add(PreferenceBinding(Type.Text, "pinSHA256"))
    private val allowInsecure = pbm.add(PreferenceBinding(Type.Bool, "allowInsecure"))
    private val upMbps = pbm.add(PreferenceBinding(Type.TextToInt, "upMbps"))
    private val downMbps = pbm.add(PreferenceBinding(Type.TextToInt, "downMbps"))

    override fun WhyNetBean.init() {
        pbm.writeToCacheAll(this)
    }

    override fun WhyNetBean.serialize() {
        pbm.fromCacheAll(this)
    }

    override fun PreferenceFragmentCompat.createPreferences(
        savedInstanceState: Bundle?,
        rootKey: String?
    ) {
        addPreferencesFromResource(R.xml.whynet_preferences)

        findPreference<EditTextPreference>(Key.SERVER_PORT)!!.apply {
            setOnBindEditTextListener(EditTextPreferenceModifiers.Port)
        }
        findPreference<EditTextPreference>("udpPort")!!.apply {
            setOnBindEditTextListener(EditTextPreferenceModifiers.Number)
        }
        findPreference<EditTextPreference>("token")!!.apply {
            summaryProvider = PasswordSummaryProvider
        }
        findPreference<EditTextPreference>("upMbps")!!.apply {
            setOnBindEditTextListener(EditTextPreferenceModifiers.Number)
        }
        findPreference<EditTextPreference>("downMbps")!!.apply {
            setOnBindEditTextListener(EditTextPreferenceModifiers.Number)
        }
    }
}
