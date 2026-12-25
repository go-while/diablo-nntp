SPD_RE='^TestSpdStore$/^(plain|wirefast)$' SPD_ROUNDS=7 SPD_ONLY='' SPD_MAX=1900
export SPD_RE SPD_ROUNDS SPD_ONLY SPD_MAX
. tests/e2e/zz_spd.sh
